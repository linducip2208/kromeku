package auth

import (
	"database/sql"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"universalscraper/internal/apperr"
	"universalscraper/internal/audit"
	"universalscraper/internal/httpapi"
	"universalscraper/internal/httpx"
	"universalscraper/internal/identity"
)

type Handler struct {
	svc *Service
	db  *sql.DB
}

func NewHandler(svc *Service, db *sql.DB) *Handler { return &Handler{svc: svc, db: db} }

func (h *Handler) RegisterPublic(r chi.Router) {
	r.Post("/auth/register", h.register)
	r.Post("/auth/login", h.login)
	r.Post("/auth/refresh", h.refresh)
	r.Post("/auth/accept-invite", h.acceptInvite)
	r.Post("/auth/forgot-password", h.forgotPassword)
	r.Post("/auth/reset-password", h.resetPassword)
	r.Post("/auth/verify-email", h.verifyEmail)
	r.Get("/auth/dev-credentials", h.devCredentials)
}

// devCredentials exposes the bootstrap platform-admin credentials for local
// development only. The endpoint returns 404 in production or when disabled.
func (h *Handler) devCredentials(w http.ResponseWriter, r *http.Request) {
	cfg := h.svc.cfg
	if cfg.IsProd() || !cfg.ShowDevCredentials || cfg.PlatformAdminEmail == "" || cfg.PlatformAdminPassword == "" {
		httpx.Fail(w, r, apperr.NotFound("resource"))
		return
	}
	httpx.OK(w, r, map[string]any{
		"email":    cfg.PlatformAdminEmail,
		"password": cfg.PlatformAdminPassword,
		"note":     "Development bootstrap credentials from the API environment. Never exposed in production.",
	}, nil)
}

func (h *Handler) Routes(r chi.Router) {
	r.Get("/auth/me", h.me)
	r.Patch("/auth/me", h.updateMe)
	r.Post("/auth/logout", h.logout)
	r.Post("/auth/password", h.changePassword)
	r.Post("/auth/verification/resend", h.resendVerification)

	r.Get("/auth/2fa", h.twoFactorStatus)
	r.Post("/auth/2fa/setup", h.setup2FA)
	r.Post("/auth/2fa/enable", h.enable2FA)
	r.Post("/auth/2fa/disable", h.disable2FA)

	r.Route("/users", func(r chi.Router) {
		r.Get("/", h.listUsers)
		r.With(httpapi.RequirePermission(PermUsersManage)).Post("/", h.createUser)
		r.With(httpapi.RequirePermission(PermUsersManage)).Patch("/{id}", h.updateUser)
		r.With(httpapi.RequirePermission(PermUsersManage)).Delete("/{id}", h.disableUser)
		r.With(httpapi.RequireRole(RoleOwner)).Post("/{id}/transfer-owner", h.transferOwner)
		r.With(httpapi.RequirePermission(PermUsersManage)).Get("/invitations", h.listInvites)
		r.With(httpapi.RequirePermission(PermUsersManage)).Post("/invitations", h.invite)
		r.With(httpapi.RequirePermission(PermUsersManage)).Delete("/invitations/{id}", h.revokeInvite)
	})

	r.Get("/roles", h.listRoles)
	r.Get("/permissions", h.listPermissions)
	r.With(httpapi.RequirePermission(PermUsersManage)).Patch("/roles/{key}", h.updateRolePermissions)

	r.Get("/organization", h.getTenant)
	r.With(httpapi.RequirePermission(PermSettingsManage)).Patch("/organization", h.updateTenant)
	r.With(httpapi.RequirePermission(PermSettingsManage)).Post("/organization/onboarding/complete", h.completeOnboarding)
}

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	var in RegisterInput
	if err := httpx.DecodeJSON(w, r, &in, 64<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	sess, err := h.svc.Register(r.Context(), in, r.UserAgent(), httpapi.ClientIP(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.WriteAs(r.Context(), h.db, sess.Tenant.ID, sess.User.ID, "user", "tenant.register", "tenant", sess.Tenant.ID,
		map[string]any{"email": sess.User.Email}, r)
	httpx.Created(w, r, sess)
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var in LoginInput
	if err := httpx.DecodeJSON(w, r, &in, 32<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	sess, err := h.svc.Login(r.Context(), in, r.UserAgent(), httpapi.ClientIP(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.WriteAs(r.Context(), h.db, sess.Tenant.ID, sess.User.ID, "user", "auth.login", "user", sess.User.ID, nil, r)
	httpx.OK(w, r, sess, nil)
}

func (h *Handler) refresh(w http.ResponseWriter, r *http.Request) {
	var in RefreshInput
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	sess, err := h.svc.Refresh(r.Context(), in, r.UserAgent(), httpapi.ClientIP(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, sess, nil)
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	var in RefreshInput
	_ = httpx.DecodeJSON(w, r, &in, 16<<10) // body optional
	if err := h.svc.Logout(r.Context(), in.RefreshToken); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if p, ok := identity.From(r.Context()); ok {
		audit.Write(r.Context(), h.db, r, "auth.logout", "user", p.UserID, nil)
	}
	httpx.NoContent(w)
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	sess, err := h.svc.Me(r.Context(), p)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	usage, uerr := h.svc.billing.UsageSummary(r.Context(), p.TenantID)
	if uerr != nil {
		usage = nil
	}
	httpx.OK(w, r, map[string]any{"session": sess, "usage": usage}, nil)
}

func (h *Handler) updateMe(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 8<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	u, err := h.svc.UpdateProfile(r.Context(), p, in.Name)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "user.update", "user", p.UserID, nil)
	httpx.OK(w, r, u, nil)
}

func (h *Handler) changePassword(w http.ResponseWriter, r *http.Request) {
	var in ChangePasswordInput
	if err := httpx.DecodeJSON(w, r, &in, 8<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	if err := h.svc.ChangePassword(r.Context(), p, in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "auth.password_change", "user", p.UserID, nil)
	httpx.NoContent(w)
}

// forgotPassword never reveals whether an address is registered. Outside
// production the generated link is included so a self-hosted operator can
// finish recovery when SMTP is not configured.
func (h *Handler) forgotPassword(w http.ResponseWriter, r *http.Request) {
	var in ForgotPasswordInput
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	res, err := h.svc.ForgotPassword(r.Context(), in, httpapi.ClientIP(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	payload := map[string]any{
		"message":    "If an account exists for that address, a reset link has been sent.",
		"email_sent": res.EmailSent,
	}
	if !h.svc.cfg.IsProd() && res.Link != "" {
		payload["reset_url"] = res.Link
		payload["note"] = "Development only: returned because this instance is not running in production."
	}
	httpx.OK(w, r, payload, nil)
}

func (h *Handler) resetPassword(w http.ResponseWriter, r *http.Request) {
	var in ResetPasswordInput
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	u, err := h.svc.ResetPassword(r.Context(), in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.WriteAs(r.Context(), h.db, u.TenantID, u.ID, "user", "auth.password_reset", "user", u.ID,
		map[string]any{"sessions_revoked": true}, r)
	httpx.OK(w, r, map[string]any{"message": "Password updated. Sign in with your new password."}, nil)
}

func (h *Handler) verifyEmail(w http.ResponseWriter, r *http.Request) {
	var in VerifyEmailInput
	if err := httpx.DecodeJSON(w, r, &in, 8<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	u, err := h.svc.VerifyEmail(r.Context(), in.Token)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.WriteAs(r.Context(), h.db, u.TenantID, u.ID, "user", "auth.email_verified", "user", u.ID, nil, r)
	httpx.OK(w, r, map[string]any{"email_verified": true, "email": u.Email}, nil)
}

func (h *Handler) resendVerification(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	res, err := h.svc.ResendVerification(r.Context(), p)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	payload := map[string]any{"email_sent": res.EmailSent}
	if !h.svc.cfg.IsProd() && res.Link != "" {
		payload["verify_url"] = res.Link
	}
	httpx.OK(w, r, payload, nil)
}

func (h *Handler) listUsers(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	users, err := h.svc.ListUsers(r.Context(), p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	invites, _ := h.svc.ListInvites(r.Context(), p.TenantID)
	httpx.OK(w, r, map[string]any{"users": users, "invitations": invites}, nil)
}

func (h *Handler) createUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		Email    string `json:"email"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	u, err := h.svc.CreateUser(r.Context(), p, in.Name, in.Email, in.Password, in.Role)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "user.create", "user", u.ID, map[string]any{"email": u.Email, "role": u.Role})
	httpx.Created(w, r, u)
}

func (h *Handler) updateUser(w http.ResponseWriter, r *http.Request) {
	var in UpdateUserInput
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	u, err := h.svc.UpdateUser(r.Context(), p, chi.URLParam(r, "id"), in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "user.update", "user", u.ID, nil)
	httpx.OK(w, r, u, nil)
}

func (h *Handler) disableUser(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	disabled := "disabled"
	u, err := h.svc.UpdateUser(r.Context(), p, chi.URLParam(r, "id"), UpdateUserInput{Status: &disabled})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "user.disable", "user", u.ID, nil)
	httpx.OK(w, r, u, nil)
}

func (h *Handler) transferOwner(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	target := chi.URLParam(r, "id")
	u, err := h.svc.TransferOwnership(r.Context(), p, target)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "user.transfer_owner", "user", target, map[string]any{
		"previous_owner": p.UserID,
	})
	httpx.OK(w, r, u, nil)
}

func (h *Handler) invite(w http.ResponseWriter, r *http.Request) {
	var in InviteInput
	if err := httpx.DecodeJSON(w, r, &in, 8<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	token, inv, emailSent, err := h.svc.Invite(r.Context(), p, in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "user.invite", "invitation", inv.ID, map[string]any{"email": inv.Email, "role": inv.Role, "email_sent": emailSent})
	// Email is attempted only when SMTP is configured. The one-time link is still
	// returned so the workspace can share it through another channel.
	httpx.Created(w, r, map[string]any{
		"invitation":   inv,
		"invite_token": token,
		"accept_url":   strings.TrimRight(h.svc.cfg.PublicURL, "/") + "/accept-invite?token=" + token,
		"email_sent":   emailSent,
	})
}

func (h *Handler) listInvites(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	invites, err := h.svc.ListInvites(r.Context(), p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, invites, nil)
}

func (h *Handler) revokeInvite(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	if err := h.svc.RevokeInvite(r.Context(), p.TenantID, chi.URLParam(r, "id")); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "user.invite_revoke", "invitation", chi.URLParam(r, "id"), nil)
	httpx.NoContent(w)
}

// ------------------------------------------------------------- roles -------

func (h *Handler) listRoles(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	roles, err := h.svc.Roles(r.Context(), p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, roles, nil)
}

func (h *Handler) listPermissions(w http.ResponseWriter, r *http.Request) {
	httpx.OK(w, r, PermissionCatalog(), nil)
}

func (h *Handler) updateRolePermissions(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Permissions []string `json:"permissions"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 32<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	role := chi.URLParam(r, "key")
	updated, err := h.svc.SetRolePermissions(r.Context(), p.TenantID, role, p.UserID, in.Permissions)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "role.permissions_update", "role", role, map[string]any{
		"permissions": updated.Permissions,
	})
	httpx.OK(w, r, updated, nil)
}

func (h *Handler) acceptInvite(w http.ResponseWriter, r *http.Request) {
	var in AcceptInviteInput
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	sess, err := h.svc.AcceptInvite(r.Context(), in, r.UserAgent(), httpapi.ClientIP(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.WriteAs(r.Context(), h.db, sess.Tenant.ID, sess.User.ID, "user", "user.invite_accept", "user", sess.User.ID, nil, r)
	httpx.Created(w, r, sess)
}

func (h *Handler) getTenant(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	t, err := h.svc.Tenant(r.Context(), p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	ent, err := h.svc.billing.ForTenant(r.Context(), p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, map[string]any{"organization": t, "entitlements": ent}, nil)
}

func (h *Handler) updateTenant(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name      string `json:"name"`
		LegalName string `json:"legal_name"`
		TaxID     string `json:"tax_id"`
		Phone     string `json:"phone"`
		Address   string `json:"address"`
		LogoURL   string `json:"logo_url"`
		Currency  string `json:"currency"`
		Timezone  string `json:"timezone"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 32<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	t, err := h.svc.UpdateTenant(r.Context(), p.TenantID, &Tenant{
		Name: in.Name, LegalName: in.LegalName, TaxID: in.TaxID, Phone: in.Phone,
		Address: in.Address, LogoURL: in.LogoURL, Currency: in.Currency, Timezone: in.Timezone,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "tenant.update", "tenant", t.ID, nil)
	httpx.OK(w, r, t, nil)
}

func (h *Handler) completeOnboarding(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	if err := h.svc.CompleteOnboarding(r.Context(), p.TenantID); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "tenant.onboarding_complete", "tenant", p.TenantID, nil)
	httpx.NoContent(w)
}

func (h *Handler) twoFactorStatus(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	status, err := h.svc.TwoFactorStatus(r.Context(), p.UserID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, status, nil)
}

func (h *Handler) setup2FA(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	u, err := h.svc.repo.UserByID(r.Context(), p.UserID)
	if err != nil {
		httpx.Fail(w, r, apperr.ErrNotFound)
		return
	}
	secret, otpauth, err := h.svc.SetupTwoFactor(r.Context(), u)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, map[string]any{"secret": secret, "otpauth_url": otpauth, "issuer": "Kromeku"}, nil)
}

func (h *Handler) enable2FA(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 8<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	u, err := h.svc.repo.UserByID(r.Context(), p.UserID)
	if err != nil {
		httpx.Fail(w, r, apperr.ErrNotFound)
		return
	}
	codes, err := h.svc.EnableTwoFactor(r.Context(), u, in.Code)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "auth.2fa_enable", "user", p.UserID, nil)
	httpx.OK(w, r, map[string]any{"recovery_codes": codes, "enabled": true}, nil)
}

func (h *Handler) disable2FA(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 8<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	u, err := h.svc.repo.UserByID(r.Context(), p.UserID)
	if err != nil {
		httpx.Fail(w, r, apperr.ErrNotFound)
		return
	}
	if err := h.svc.DisableTwoFactor(r.Context(), u, in.Password, in.Code); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "auth.2fa_disable", "user", p.UserID, nil)
	httpx.OK(w, r, map[string]any{"enabled": false}, nil)
}

// IsNotFound is a helper used by handlers above when mapping repository errors.
