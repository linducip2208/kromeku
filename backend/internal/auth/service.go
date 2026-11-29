package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"sync"
	"time"

	"universalscraper/internal/apperr"
	"universalscraper/internal/billing"
	"universalscraper/internal/catalog"
	"universalscraper/internal/config"
	"universalscraper/internal/identity"
	"universalscraper/internal/ids"
	mailer "universalscraper/internal/mail"
	"universalscraper/internal/ratelimit"
	"universalscraper/internal/security"
)

const (
	trialDays     = 14
	trialCredits  = 2000
	inviteTTL     = 7 * 24 * time.Hour
	refreshPrefix = "rt"
)

type Service struct {
	db      *sql.DB
	repo    *Repo
	tm      *security.TokenManager
	billing *billing.Service
	cfg     *config.Config
	log     *slog.Logger
	cipher  *security.Cipher
	mailer  mailer.Sender

	mu       sync.Mutex
	attempts map[string]*loginAttempt

	permMu    sync.RWMutex
	permCache map[string]permCacheEntry

	sharedLogin    *ratelimit.Limiter
	sharedRecovery *ratelimit.Limiter
}

type loginAttempt struct {
	count int
	until time.Time
}

func NewService(db *sql.DB, tm *security.TokenManager, billingSvc *billing.Service, cfg *config.Config, log *slog.Logger, cipher *security.Cipher, mailer mailer.Sender) *Service {
	return &Service{db: db, repo: NewRepo(db), tm: tm, billing: billingSvc, cfg: cfg, log: log,
		cipher: cipher, mailer: mailer, attempts: map[string]*loginAttempt{},
		permCache: map[string]permCacheEntry{}}
}

// ------------------------------------------------------------- validation --

var emailRe = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]{2,}$`)

func normalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func validEmail(e string) bool {
	if len(e) > 190 || !emailRe.MatchString(e) {
		return false
	}
	_, err := mail.ParseAddress(e)
	return err == nil
}

func validateName(s string) error {
	n := len([]rune(strings.TrimSpace(s)))
	if n < 2 || n > 120 {
		return errors.New("must be between 2 and 120 characters")
	}
	return nil
}

// throttle performs a fixed-window login attempt check keyed by IP and email.
func (s *Service) throttle(key string) error {
	return s.throttleWith(key, 10, "rate_limited", "Too many login attempts. Try again shortly.")
}

func (s *Service) throttleWith(key string, limit int, code, message string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, a := range s.attempts {
		if now.After(a.until) {
			delete(s.attempts, k)
		}
	}
	a, ok := s.attempts[key]
	if !ok {
		s.attempts[key] = &loginAttempt{count: 1, until: now.Add(time.Minute)}
		return nil
	}
	if a.count >= limit {
		return apperr.New(http.StatusTooManyRequests, code, message)
	}
	a.count++
	return nil
}

func (s *Service) resetThrottle(key string) {
	s.mu.Lock()
	delete(s.attempts, key)
	s.mu.Unlock()
}

// SetSharedLimiters enables database-backed counters so the limit is enforced
// across API instances. A database error falls back to the in-process limiter
// rather than locking every user out.
func (s *Service) SetSharedLimiters(login, recovery *ratelimit.Limiter) {
	s.sharedLogin = login
	s.sharedRecovery = recovery
}

func (s *Service) sharedThrottle(ctx context.Context, limiter *ratelimit.Limiter, key, code, message string) error {
	if limiter == nil {
		return nil
	}
	decision, err := limiter.Allow(ctx, key)
	if err != nil {
		s.log.Warn("shared rate limiter unavailable", "error", err)
		return nil
	}
	if !decision.Allowed {
		return apperr.New(http.StatusTooManyRequests, code, message)
	}
	return nil
}

// ----------------------------------------------------------------- register --

func (s *Service) Register(ctx context.Context, in RegisterInput, ua, ip string) (*Session, error) {
	fields := map[string]string{}
	orgName := strings.TrimSpace(in.OrganizationName)
	if len([]rune(orgName)) < 2 || len(orgName) > 160 {
		fields["organization_name"] = "must be between 2 and 160 characters"
	}
	if err := validateName(in.Name); err != nil {
		fields["name"] = err.Error()
	}
	email := normalizeEmail(in.Email)
	if !validEmail(email) {
		fields["email"] = "must be a valid email address"
	}
	if err := security.ValidatePassword(in.Password); err != nil {
		fields["password"] = err.Error()
	}
	if len(fields) > 0 {
		return nil, apperr.Validation(fields)
	}
	taken, err := s.repo.EmailTaken(ctx, email)
	if err != nil {
		return nil, err
	}
	if taken {
		return nil, apperr.New(http.StatusConflict, "email_taken", "An account with this email already exists")
	}
	hash, err := security.HashPassword(in.Password)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	tenantID := ids.New()
	userID := ids.New()
	slug, err := s.uniqueSlug(ctx, orgName)
	if err != nil {
		return nil, err
	}
	trialEnd := now.AddDate(0, 0, trialDays)
	tz := strings.TrimSpace(in.Timezone)
	if tz == "" {
		tz = "Asia/Jakarta"
	}
	tenant := &Tenant{ID: tenantID, Name: orgName, Slug: slug, Plan: "pro", Status: "active",
		Currency: "IDR", Timezone: tz, OnboardingStep: "registered", CreatedAt: now, UpdatedAt: now}
	user := &User{ID: userID, TenantID: tenantID, Email: email, PasswordHash: hash, Name: strings.TrimSpace(in.Name),
		Role: RoleOwner, Status: "active", CreatedAt: now, UpdatedAt: now}

	err = runTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := s.repo.InsertTenant(ctx, tx, tenant); err != nil {
			return err
		}
		if err := s.repo.InsertUser(ctx, tx, user); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO subscriptions
			(id, tenant_id, plan_id, billing_interval, status, seats, current_period_start, current_period_end, trial_ends_at, created_at, updated_at)
			VALUES (?, ?, 'pro', 'monthly', 'trialing', 1, ?, ?, ?, ?, ?)`,
			ids.New(), tenantID, now.Format("2006-01-02"), trialEnd.Format("2006-01-02"), trialEnd, now, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO credit_accounts (tenant_id, balance, lifetime_granted, lifetime_used, updated_at)
			VALUES (?, ?, ?, 0, ?)`, tenantID, trialCredits, trialCredits, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO credit_ledger (id, tenant_id, delta, balance_after, reason, reference, created_at)
			VALUES (?, ?, ?, ?, 'trial_grant', 'trial', ?)`, ids.New(), tenantID, trialCredits, trialCredits, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO notifications (id, tenant_id, user_id, kind, title, body, level, created_at)
			VALUES (?, ?, ?, 'welcome', 'Welcome to Kromeku', 'Your 14-day Pro trial is active. Install the Chrome extension to start extracting products.', 'success', ?)`,
			ids.New(), tenantID, userID, now); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.billing.Invalidate(tenantID)
	sess, err := s.issueSession(ctx, user, tenant, ua, ip)
	if err != nil {
		return nil, err
	}
	// Best effort: a mail outage must never break registration.
	if _, verr := s.SendVerification(ctx, user); verr != nil {
		s.log.Warn("verification email failed", "error", verr, "user", user.ID)
	}
	return sess, nil
}

func (s *Service) uniqueSlug(ctx context.Context, name string) (string, error) {
	base := catalog.Slugify(name)
	if base == "product" {
		base = "workspace"
	}
	if len(base) > 60 {
		base = strings.Trim(base[:60], "-")
	}
	for i := 0; i < 6; i++ {
		candidate := base
		if i > 0 {
			candidate = fmt.Sprintf("%s-%s", base, strings.ToLower(ids.Secret(3)))
		}
		exists, err := s.repo.SlugExists(ctx, candidate)
		if err != nil {
			return "", err
		}
		if !exists {
			return candidate, nil
		}
	}
	return base + "-" + ids.Secret(6), nil
}

// -------------------------------------------------------------------- login --

func (s *Service) Login(ctx context.Context, in LoginInput, ua, ip string) (*Session, error) {
	email := normalizeEmail(in.Email)
	key := ip + "|" + email
	if err := s.throttle(key); err != nil {
		return nil, err
	}
	if err := s.sharedThrottle(ctx, s.sharedLogin, "login:"+key, "rate_limited", "Too many login attempts. Try again shortly."); err != nil {
		return nil, err
	}
	u, err := s.repo.UserByEmail(ctx, email)
	if err != nil {
		if IsNoRows(err) {
			// Constant-ish work to avoid user enumeration timing.
			security.VerifyPassword("$2a$12$abcdefghijklmnopqrstuvwxyz0123456789012345678901234", in.Password)
			return nil, apperr.New(http.StatusUnauthorized, "invalid_credentials", "Invalid email or password")
		}
		return nil, err
	}
	if !security.VerifyPassword(u.PasswordHash, in.Password) {
		return nil, apperr.New(http.StatusUnauthorized, "invalid_credentials", "Invalid email or password")
	}
	if u.Status != "active" {
		return nil, apperr.New(http.StatusForbidden, "account_disabled", "This account has been disabled")
	}
	if u.TOTPEnabled {
		if strings.TrimSpace(in.TOTPCode) == "" {
			return nil, apperr.New(http.StatusUnauthorized, "totp_required", "Two-factor authentication code required")
		}
		ok, err := s.verifySecondFactor(ctx, u, in.TOTPCode)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, apperr.New(http.StatusUnauthorized, "invalid_totp", "Invalid two-factor code")
		}
	}
	tenant, err := s.repo.TenantByID(ctx, u.TenantID)
	if err != nil {
		return nil, err
	}
	if tenant.Status == "closed" {
		return nil, apperr.New(http.StatusForbidden, "tenant_closed", "This workspace is closed")
	}
	if tenant.Status == "suspended" && !u.PlatformAdmin {
		return nil, apperr.New(http.StatusForbidden, "tenant_suspended", "This workspace is suspended. Contact support.")
	}
	s.resetThrottle(key)
	s.repo.TouchLogin(ctx, u.ID)
	return s.issueSession(ctx, u, tenant, ua, ip)
}

func (s *Service) issueSession(ctx context.Context, u *User, tenant *Tenant, ua, ip string) (*Session, error) {
	claims := &security.Claims{Sub: u.ID, Tid: u.TenantID, Role: u.Role, Email: u.Email, Name: u.Name}
	access, err := s.tm.Issue(claims)
	if err != nil {
		return nil, err
	}
	rt := security.NewOpaqueToken(refreshPrefix)
	expires := time.Now().UTC().Add(s.cfg.RefreshTTL)
	err = runTx(ctx, s.db, func(tx *sql.Tx) error {
		return s.repo.InsertRefresh(ctx, tx, ids.New(), u.TenantID, u.ID, rt.Hash, expires, ua, ip)
	})
	if err != nil {
		return nil, err
	}
	ent, err := s.billing.ForTenant(ctx, u.TenantID)
	if err != nil {
		return nil, err
	}
	perms, _ := s.RolePermissions(ctx, u.TenantID, u.Role)
	return &Session{
		AccessToken: access, TokenType: "Bearer", ExpiresIn: int(s.tm.TTL().Seconds()),
		RefreshToken: rt.Value, User: u.Public(), Tenant: *tenant, Entitlements: ent, Permissions: perms,
	}, nil
}

func (s *Service) Refresh(ctx context.Context, in RefreshInput, ua, ip string) (*Session, error) {
	if strings.TrimSpace(in.RefreshToken) == "" {
		return nil, apperr.ErrUnauthorized
	}
	hash := security.HashToken(in.RefreshToken)
	var userID, tenantID, rowID string
	var expires time.Time
	var revoked sql.NullTime
	err := runTx(ctx, s.db, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT id, tenant_id, user_id, expires_at, revoked_at FROM refresh_tokens WHERE token_hash = ? FOR UPDATE`, hash).
			Scan(&rowID, &tenantID, &userID, &expires, &revoked)
		if err != nil {
			return err
		}
		if revoked.Valid || time.Now().UTC().After(expires) {
			return errors.New("refresh token is not active")
		}
		return s.repo.RevokeRefresh(ctx, tx, rowID)
	})
	if err != nil {
		return nil, apperr.New(http.StatusUnauthorized, "invalid_refresh_token", "Session expired. Please sign in again.")
	}
	u, err := s.repo.UserByID(ctx, userID)
	if err != nil || u.Status != "active" {
		return nil, apperr.ErrUnauthorized
	}
	tenant, err := s.repo.TenantByID(ctx, tenantID)
	if err != nil {
		return nil, apperr.ErrUnauthorized
	}
	if tenant.Status == "suspended" && !u.PlatformAdmin {
		return nil, apperr.New(http.StatusForbidden, "tenant_suspended", "This workspace is suspended")
	}
	return s.issueSession(ctx, u, tenant, ua, ip)
}

func (s *Service) Logout(ctx context.Context, refreshToken string) error {
	if strings.TrimSpace(refreshToken) == "" {
		if p, ok := identity.From(ctx); ok {
			return s.repo.RevokeAllRefresh(ctx, p.UserID)
		}
		return nil
	}
	hash := security.HashToken(refreshToken)
	_, err := s.db.ExecContext(ctx, `UPDATE refresh_tokens SET revoked_at = UTC_TIMESTAMP(3) WHERE token_hash = ? AND revoked_at IS NULL`, hash)
	return err
}

// ------------------------------------------------------------- authenticate --

func (s *Service) Authenticate(ctx context.Context, token string) (*identity.Principal, error) {
	switch {
	case strings.HasPrefix(token, "usk_"):
		return s.authenticateAPIKey(ctx, token)
	case strings.HasPrefix(token, "usext_"):
		return s.authenticateExtensionToken(ctx, token)
	default:
		return s.authenticateJWT(ctx, token)
	}
}

func (s *Service) authenticateJWT(ctx context.Context, token string) (*identity.Principal, error) {
	claims, err := s.tm.Parse(token)
	if err != nil {
		return nil, apperr.ErrUnauthorized
	}
	u, err := s.repo.UserByID(ctx, claims.Sub)
	if err != nil || u.Status != "active" || u.TenantID != claims.Tid {
		return nil, apperr.ErrUnauthorized
	}
	p := s.principalForUser(ctx, u)
	if u.PlatformAdmin {
		p.Role = RolePlatformAdmin
	}
	p.TokenID = claims.Jti
	return p, nil
}

func (s *Service) authenticateAPIKey(ctx context.Context, token string) (*identity.Principal, error) {
	prefix, ok := security.ParseOpaque("usk", token)
	if !ok {
		return nil, apperr.ErrUnauthorized
	}
	id, tenantID, userID, hash, scopesRaw, expires, revoked, lastUsed, err := s.repo.APIKeyByPrefix(ctx, prefix)
	if err != nil {
		return nil, apperr.ErrUnauthorized
	}
	if revoked.Valid || (expires.Valid && time.Now().UTC().After(expires.Time)) {
		return nil, apperr.ErrUnauthorized
	}
	if security.HashToken(token) != hash {
		return nil, apperr.ErrUnauthorized
	}
	u, err := s.repo.UserByID(ctx, userID)
	if err != nil || u.Status != "active" || u.TenantID != tenantID {
		return nil, apperr.ErrUnauthorized
	}
	if !lastUsed.Valid || time.Since(lastUsed.Time) > time.Minute {
		s.repo.TouchAPIKey(ctx, id)
	}
	scopes := decodeScopes(scopesRaw)
	rolePerms, _ := s.RolePermissions(ctx, u.TenantID, u.Role)
	scopes = intersectScopes(scopes, rolePerms)
	return &identity.Principal{UserID: u.ID, TenantID: u.TenantID, Email: u.Email, Name: u.Name,
		Role: u.Role, Scopes: scopes, ActorType: "api_key", TokenID: id}, nil
}

func (s *Service) authenticateExtensionToken(ctx context.Context, token string) (*identity.Principal, error) {
	hash := security.HashToken(token)
	id, tenantID, userID, storedHash, scopesRaw, expires, revoked, lastSeen, err := s.repo.ExtensionTokenByHash(ctx, hash)
	if err != nil {
		return nil, apperr.ErrUnauthorized
	}
	if revoked.Valid || time.Now().UTC().After(expires.Time) || storedHash != hash {
		return nil, apperr.ErrUnauthorized
	}
	u, err := s.repo.UserByID(ctx, userID)
	if err != nil || u.Status != "active" || u.TenantID != tenantID {
		return nil, apperr.ErrUnauthorized
	}
	if !lastSeen.Valid || time.Since(lastSeen.Time) > 2*time.Minute {
		s.repo.TouchExtensionToken(ctx, id)
	}
	scopes := decodeScopes(scopesRaw)
	rolePerms, _ := s.RolePermissions(ctx, u.TenantID, u.Role)
	scopes = intersectScopes(scopes, rolePerms)
	return &identity.Principal{UserID: u.ID, TenantID: u.TenantID, Email: u.Email, Name: u.Name,
		Role: u.Role, Scopes: scopes, ActorType: "extension", TokenID: id}, nil
}

// principalForUser resolves the effective permission set for an interactive
// session, honouring tenant-level role overrides.
func (s *Service) principalForUser(ctx context.Context, u *User) *identity.Principal {
	scopes, err := s.RolePermissions(ctx, u.TenantID, u.Role)
	if err != nil || len(scopes) == 0 {
		scopes = defaultPermissions(u.Role)
	}
	if u.PlatformAdmin {
		scopes = []string{"*"}
	}
	return &identity.Principal{
		UserID: u.ID, TenantID: u.TenantID, Email: u.Email, Name: u.Name,
		Role: u.Role, Scopes: scopes, ActorType: "user",
	}
}

// intersectScopes narrows stored credential scopes with the permissions the
// role currently holds. A "*" on either side means "all", so the other side
// wins; this makes a demotion take effect without waiting for the key to
// expire.
func intersectScopes(stored, role []string) []string {
	hasAll := func(list []string) bool {
		for _, s := range list {
			if s == "*" {
				return true
			}
		}
		return false
	}
	if hasAll(role) {
		return stored
	}
	if hasAll(stored) {
		return role
	}
	allowed := map[string]bool{}
	for _, s := range role {
		allowed[s] = true
	}
	out := make([]string, 0, len(stored))
	for _, s := range stored {
		if allowed[s] {
			out = append(out, s)
		}
	}
	return out
}

func decodeScopes(raw []byte) []string {
	var out []string
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	if len(out) == 0 {
		return []string{}
	}
	return out
}

// ---------------------------------------------------------------- self/me --

func (s *Service) Me(ctx context.Context, p *identity.Principal) (*Session, error) {
	u, err := s.repo.UserByID(ctx, p.UserID)
	if err != nil {
		return nil, apperr.ErrNotFound
	}
	tenant, err := s.repo.TenantByID(ctx, u.TenantID)
	if err != nil {
		return nil, apperr.ErrNotFound
	}
	ent, err := s.billing.ForTenant(ctx, u.TenantID)
	if err != nil {
		return nil, err
	}
	bal, _ := s.billing.CreditBalance(ctx, u.TenantID)
	_ = bal
	perms, _ := s.RolePermissions(ctx, u.TenantID, u.Role)
	if u.PlatformAdmin {
		perms = []string{"*"}
	}
	return &Session{User: u.Public(), Tenant: *tenant, Entitlements: ent, Permissions: perms}, nil
}

func (s *Service) UpdateProfile(ctx context.Context, p *identity.Principal, name string) (*PublicUser, error) {
	if err := validateName(name); err != nil {
		return nil, apperr.InvalidField("name", err.Error())
	}
	if err := s.repo.UpdateUserFields(ctx, p.TenantID, p.UserID, &name, nil, nil); err != nil {
		return nil, err
	}
	u, err := s.repo.UserByID(ctx, p.UserID)
	if err != nil {
		return nil, err
	}
	pub := u.Public()
	return &pub, nil
}

func (s *Service) ChangePassword(ctx context.Context, p *identity.Principal, in ChangePasswordInput) error {
	u, err := s.repo.UserByID(ctx, p.UserID)
	if err != nil {
		return apperr.ErrUnauthorized
	}
	if !security.VerifyPassword(u.PasswordHash, in.CurrentPassword) {
		return apperr.InvalidField("current_password", "current password is incorrect")
	}
	if err := security.ValidatePassword(in.NewPassword); err != nil {
		return apperr.InvalidField("new_password", err.Error())
	}
	if in.CurrentPassword == in.NewPassword {
		return apperr.InvalidField("new_password", "new password must differ from the current password")
	}
	hash, err := security.HashPassword(in.NewPassword)
	if err != nil {
		return err
	}
	if err := s.repo.UpdatePassword(ctx, u.ID, hash); err != nil {
		return err
	}
	return s.repo.RevokeAllRefresh(ctx, u.ID)
}

// ------------------------------------------------------------------- users --

func (s *Service) ListUsers(ctx context.Context, tenantID string) ([]PublicUser, error) {
	users, err := s.repo.Users(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := make([]PublicUser, 0, len(users))
	for _, u := range users {
		out = append(out, u.Public())
	}
	return out, nil
}

func (s *Service) Invite(ctx context.Context, p *identity.Principal, in InviteInput) (string, *Invitation, bool, error) {
	email := normalizeEmail(in.Email)
	if !validEmail(email) {
		return "", nil, false, apperr.InvalidField("email", "must be a valid email address")
	}
	if !tenantRoles[in.Role] || in.Role == RoleOwner {
		return "", nil, false, apperr.InvalidField("role", "role must be one of: admin, manager, analyst, viewer")
	}
	if err := s.billing.EnsureSeatCapacity(ctx, p.TenantID); err != nil {
		return "", nil, false, err
	}
	taken, err := s.repo.EmailTaken(ctx, email)
	if err != nil {
		return "", nil, false, err
	}
	if taken {
		return "", nil, false, apperr.New(http.StatusConflict, "email_taken", "A user with this email already exists")
	}
	tok := security.NewOpaqueToken("uinv")
	expires := time.Now().UTC().Add(inviteTTL)
	id := ids.New()
	err = s.repo.InsertInvite(ctx, id, p.TenantID, email, in.Role, tok.Hash, p.UserID, expires)
	if err != nil {
		return "", nil, false, err
	}
	inv := &Invitation{ID: id, Email: email, Role: in.Role, ExpiresAt: expires, CreatedAt: time.Now().UTC()}
	acceptURL := strings.TrimRight(s.cfg.PublicURL, "/") + "/accept-invite?token=" + tok.Value
	emailSent := false
	if s.mailer != nil {
		tenantName := "your workspace"
		if t, terr := s.repo.TenantByID(ctx, p.TenantID); terr == nil {
			tenantName = t.Name
		}
		sendCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 12*time.Second)
		defer cancel()
		err := s.mailer.Send(sendCtx, mailer.Message{
			To:      email,
			Subject: "You are invited to " + tenantName,
			Body:    "Hello,\n\nYou have been invited to " + tenantName + " on Kromeku as " + in.Role + ".\n\nAccept the invitation (valid for 7 days):\n" + acceptURL + "\n\nIf you were not expecting this invitation, ignore this email.\n",
		})
		if err != nil {
			s.log.Warn("invitation email failed", "error", err, "tenant", p.TenantID)
		} else {
			emailSent = true
		}
	}
	return tok.Value, inv, emailSent, nil
}

func (s *Service) ListInvites(ctx context.Context, tenantID string) ([]Invitation, error) {
	return s.repo.Invites(ctx, tenantID)
}

func (s *Service) RevokeInvite(ctx context.Context, tenantID, id string) error {
	return s.repo.RevokeInvite(ctx, tenantID, id)
}

func (s *Service) AcceptInvite(ctx context.Context, in AcceptInviteInput, ua, ip string) (*Session, error) {
	if strings.TrimSpace(in.Token) == "" {
		return nil, apperr.InvalidField("token", "invitation token is required")
	}
	if err := validateName(in.Name); err != nil {
		return nil, apperr.InvalidField("name", err.Error())
	}
	if err := security.ValidatePassword(in.Password); err != nil {
		return nil, apperr.InvalidField("password", err.Error())
	}
	hash, err := security.HashPassword(in.Password)
	if err != nil {
		return nil, err
	}
	tokenHash := security.HashToken(in.Token)
	now := time.Now().UTC()
	var user *User
	var tenant *Tenant
	err = runTx(ctx, s.db, func(tx *sql.Tx) error {
		inv, err := s.repo.InviteByHash(ctx, tx, tokenHash)
		if err != nil {
			return errors.New("invitation not found")
		}
		if inv.Accepted.Valid || inv.Revoked.Valid || now.After(inv.ExpiresAt) {
			return errors.New("invitation is no longer valid")
		}
		t, err := s.repo.TenantByID(ctx, inv.TenantID)
		if err != nil || t.Status != "active" {
			return errors.New("workspace is not available")
		}
		tenant = t
		u := &User{ID: ids.New(), TenantID: inv.TenantID, Email: inv.Email, PasswordHash: hash,
			Name: strings.TrimSpace(in.Name), Role: inv.Role, Status: "active", CreatedAt: now, UpdatedAt: now, LastLoginAt: &now}
		if err := s.repo.InsertUser(ctx, tx, u); err != nil {
			return err
		}
		// Accepting an invitation proves control of the invited mailbox.
		if err := s.repo.MarkEmailVerifiedTx(ctx, tx, u.ID); err != nil {
			return err
		}
		if err := s.repo.AcceptInvite(ctx, tx, inv.ID); err != nil {
			return err
		}
		user = u
		return nil
	})
	if err != nil {
		return nil, apperr.New(http.StatusBadRequest, "invalid_invitation", err.Error())
	}
	return s.issueSession(ctx, user, tenant, ua, ip)
}

func (s *Service) UpdateUser(ctx context.Context, actor *identity.Principal, userID string, in UpdateUserInput) (*PublicUser, error) {
	target, err := s.repo.UserByID(ctx, userID)
	if err != nil || target.TenantID != actor.TenantID {
		return nil, apperr.ErrNotFound
	}
	if target.PlatformAdmin {
		return nil, apperr.ErrForbidden
	}
	var name, role, status *string
	if in.Name != nil {
		v := strings.TrimSpace(*in.Name)
		if err := validateName(v); err != nil {
			return nil, apperr.InvalidField("name", err.Error())
		}
		name = &v
	}
	if in.Role != nil {
		if *in.Role == RoleOwner {
			return nil, apperr.InvalidField("role", "ownership transfer is not supported through this endpoint")
		}
		if !tenantRoles[*in.Role] {
			return nil, apperr.InvalidField("role", "invalid role")
		}
		if target.ID == actor.UserID {
			return nil, apperr.InvalidField("role", "you cannot change your own role")
		}
		role = in.Role
	}
	if in.Status != nil {
		if *in.Status != "active" && *in.Status != "disabled" {
			return nil, apperr.InvalidField("status", "status must be active or disabled")
		}
		if target.ID == actor.UserID {
			return nil, apperr.InvalidField("status", "you cannot disable your own account")
		}
		status = in.Status
	}
	if target.Role == RoleOwner && status != nil && *status == "disabled" {
		owners, err := s.repo.CountOwners(ctx, actor.TenantID)
		if err != nil {
			return nil, err
		}
		if owners <= 1 {
			return nil, apperr.New(http.StatusConflict, "last_owner", "The workspace must keep at least one active owner")
		}
	}
	if err := s.repo.UpdateUserFields(ctx, actor.TenantID, userID, name, role, status); err != nil {
		return nil, err
	}
	if status != nil && *status == "disabled" {
		_ = s.repo.RevokeAllRefresh(ctx, userID)
	}
	u, err := s.repo.UserByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	pub := u.Public()
	return &pub, nil
}

// TransferOwnership promotes the target user to owner and demotes the current
// owner to admin in one transaction. Ownership transfer is deliberately
// explicit; changing a role through UpdateUser can never grant owner.
func (s *Service) TransferOwnership(ctx context.Context, actor *identity.Principal, targetUserID string) (*PublicUser, error) {
	// The JWT role can be stale after a demotion, so re-check the stored role.
	current, err := s.repo.UserByID(ctx, actor.UserID)
	if err != nil || current.TenantID != actor.TenantID || current.Role != RoleOwner || current.Status != "active" {
		return nil, apperr.ErrForbidden
	}
	target, err := s.repo.UserByID(ctx, targetUserID)
	if err != nil || target.TenantID != actor.TenantID {
		return nil, apperr.ErrNotFound
	}
	if target.PlatformAdmin {
		return nil, apperr.ErrForbidden
	}
	if target.Status != "active" {
		return nil, apperr.New(http.StatusConflict, "user_disabled", "The target user must be active")
	}
	if target.Role == RoleOwner {
		return nil, apperr.New(http.StatusConflict, "already_owner", "This user is already an owner")
	}
	err = runTx(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE users SET role=?, updated_at=UTC_TIMESTAMP(3)
			WHERE tenant_id=? AND id=?`, RoleAdmin, actor.TenantID, actor.UserID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE users SET role=?, updated_at=UTC_TIMESTAMP(3)
			WHERE tenant_id=? AND id=?`, RoleOwner, actor.TenantID, targetUserID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Both sessions are refreshed so the new role takes effect immediately.
	_ = s.repo.RevokeAllRefresh(ctx, actor.UserID)
	_ = s.repo.RevokeAllRefresh(ctx, targetUserID)
	u, err := s.repo.UserByID(ctx, targetUserID)
	if err != nil {
		return nil, err
	}
	pub := u.Public()
	return &pub, nil
}

// UpdateTenant updates organization profile fields.
func (s *Service) UpdateTenant(ctx context.Context, tenantID string, t *Tenant) (*Tenant, error) {
	cur, err := s.repo.TenantByID(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(t.Name) == "" {
		t.Name = cur.Name
	}
	if len([]rune(t.Name)) > 160 {
		return nil, apperr.InvalidField("name", "must be at most 160 characters")
	}
	if t.Currency == "" {
		t.Currency = cur.Currency
	}
	if len(t.Currency) != 3 {
		return nil, apperr.InvalidField("currency", "must be a 3-letter ISO code")
	}
	if t.Timezone == "" {
		t.Timezone = cur.Timezone
	}
	t.ID = cur.ID
	if err := s.repo.UpdateTenantProfile(ctx, t); err != nil {
		return nil, err
	}
	return s.repo.TenantByID(ctx, tenantID)
}

func (s *Service) CompleteOnboarding(ctx context.Context, tenantID string) error {
	return s.repo.SetOnboardingStep(ctx, tenantID, "completed", true)
}

func (s *Service) Tenant(ctx context.Context, tenantID string) (*Tenant, error) {
	return s.repo.TenantByID(ctx, tenantID)
}

// EnsurePlatformAdmin creates the platform workspace and super-admin account
// from environment configuration. It is idempotent.
func (s *Service) EnsurePlatformAdmin(ctx context.Context) error {
	email := normalizeEmail(s.cfg.PlatformAdminEmail)
	if email == "" || s.cfg.PlatformAdminPassword == "" {
		return nil
	}
	existing, err := s.repo.UserByEmail(ctx, email)
	if err == nil {
		if !existing.PlatformAdmin {
			if _, err := s.db.ExecContext(ctx, `UPDATE users SET platform_admin=1, role='owner' WHERE id=?`, existing.ID); err != nil {
				return err
			}
		}
		return nil
	}
	if !IsNoRows(err) {
		return err
	}
	if err := security.ValidatePassword(s.cfg.PlatformAdminPassword); err != nil {
		return fmt.Errorf("PLATFORM_ADMIN_PASSWORD: %w", err)
	}
	hash, err := security.HashPassword(s.cfg.PlatformAdminPassword)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	tenantID := ids.New()
	slug := "platform"
	if _, err := s.repo.TenantBySlug(ctx, slug); err == nil {
		slug = "platform-" + strings.ToLower(ids.Secret(3))
	}
	tenant := &Tenant{ID: tenantID, Name: s.cfg.PlatformTenantName, Slug: slug, Plan: "enterprise",
		Status: "active", Currency: "IDR", Timezone: "UTC", OnboardingStep: "completed", CreatedAt: now, UpdatedAt: now}
	user := &User{ID: ids.New(), TenantID: tenantID, Email: email, PasswordHash: hash,
		Name: "Platform Admin", Role: RoleOwner, PlatformAdmin: true, Status: "active", CreatedAt: now, UpdatedAt: now}
	err = runTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := s.repo.InsertTenant(ctx, tx, tenant); err != nil {
			return err
		}
		if err := s.repo.InsertUser(ctx, tx, user); err != nil {
			return err
		}
		// The operator configured this account, so it needs no verification.
		if err := s.repo.MarkEmailVerifiedTx(ctx, tx, user.ID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO subscriptions
			(id, tenant_id, plan_id, billing_interval, status, seats, current_period_start, current_period_end, created_at, updated_at)
			VALUES (?, ?, 'enterprise', 'yearly', 'active', 100, ?, ?, ?, ?)`,
			ids.New(), tenantID, now.Format("2006-01-02"), now.AddDate(1, 0, 0).Format("2006-01-02"), now, now)
		return err
	})
	if err != nil {
		return err
	}
	s.billing.Invalidate(tenantID)
	return nil
}

// -------------------------------------------------------------- admin utils --

// EnsureSystemTenant creates the hidden tenant used for platform-wide
// scheduled jobs. It has no users and no visible data.
func (s *Service) EnsureSystemTenant(ctx context.Context) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM tenants WHERE slug='system'`).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !IsNoRows(err) {
		return "", err
	}
	now := time.Now().UTC()
	id = ids.New()
	tenant := &Tenant{ID: id, Name: "Kromeku System", Slug: "system", Plan: "free",
		Status: "active", Currency: "IDR", Timezone: "UTC", OnboardingStep: "completed", CreatedAt: now, UpdatedAt: now}
	err = runTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := s.repo.InsertTenant(ctx, tx, tenant); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO subscriptions
			(id, tenant_id, plan_id, billing_interval, status, seats, current_period_start, current_period_end, created_at, updated_at)
			VALUES (?, ?, 'free', 'monthly', 'active', 1, ?, ?, ?, ?)`,
			ids.New(), id, now.Format("2006-01-02"), now.AddDate(0, 1, 0).Format("2006-01-02"), now, now)
		return err
	})
	if err != nil {
		return "", err
	}
	s.billing.Invalidate(id)
	return id, nil
}

// TenantBySlug is used by the platform console.
func (s *Service) TenantBySlug(ctx context.Context, slug string) (*Tenant, error) {
	return s.repo.TenantBySlug(ctx, slug)
}

// CreateUser provisions a user directly with a password (owner/admin action).
func (s *Service) CreateUser(ctx context.Context, actor *identity.Principal, name, email, password, role string) (*PublicUser, error) {
	name = strings.TrimSpace(name)
	email = normalizeEmail(email)
	fields := map[string]string{}
	if err := validateName(name); err != nil {
		fields["name"] = err.Error()
	}
	if !validEmail(email) {
		fields["email"] = "must be a valid email address"
	}
	if err := security.ValidatePassword(password); err != nil {
		fields["password"] = err.Error()
	}
	if !tenantRoles[role] || role == RoleOwner {
		fields["role"] = "role must be one of: admin, manager, analyst, viewer"
	}
	if len(fields) > 0 {
		return nil, apperr.Validation(fields)
	}
	if err := s.billing.EnsureSeatCapacity(ctx, actor.TenantID); err != nil {
		return nil, err
	}
	taken, err := s.repo.EmailTaken(ctx, email)
	if err != nil {
		return nil, err
	}
	if taken {
		return nil, apperr.New(http.StatusConflict, "email_taken", "A user with this email already exists")
	}
	hash, err := security.HashPassword(password)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	u := &User{ID: ids.New(), TenantID: actor.TenantID, Email: email, PasswordHash: hash, Name: name,
		Role: role, Status: "active", CreatedAt: now, UpdatedAt: now}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if err := s.repo.InsertUser(ctx, tx, u); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	pub := u.Public()
	return &pub, nil
}

// VerifyCredentials checks an email/password pair without creating a session.
func (s *Service) VerifyCredentials(ctx context.Context, email, password string) (*User, *Tenant, error) {
	u, err := s.repo.UserByEmail(ctx, normalizeEmail(email))
	if err != nil || !security.VerifyPassword(u.PasswordHash, password) {
		return nil, nil, apperr.New(http.StatusUnauthorized, "invalid_credentials", "Invalid email or password")
	}
	if u.Status != "active" {
		return nil, nil, apperr.New(http.StatusForbidden, "account_disabled", "This account has been disabled")
	}
	t, err := s.repo.TenantByID(ctx, u.TenantID)
	if err != nil {
		return nil, nil, err
	}
	if t.Status != "active" && !u.PlatformAdmin {
		return nil, nil, apperr.New(http.StatusForbidden, "tenant_suspended", "This workspace is not active")
	}
	return u, t, nil
}

// ExtensionAllowedScopes is the maximum scope set an extension token can hold.
var ExtensionAllowedScopes = []string{
	"products:read", "products:write", "extractions:read", "extractions:write", "extension:heartbeat",
}

// ExtensionScopesForRole derives extension scopes from the user's role so an
// extension credential can never exceed the permissions of the signed-in user.
func ExtensionScopesForRole(role string) []string {
	if role == RoleOwner || role == RoleAdmin || role == RolePlatformAdmin {
		return append([]string{}, ExtensionAllowedScopes...)
	}
	allowed := map[string]bool{}
	for _, s := range ExtensionAllowedScopes {
		allowed[s] = true
	}
	out := []string{"extension:heartbeat"}
	for _, s := range ScopesForTenantRole[role] {
		if allowed[s] {
			out = append(out, s)
		}
	}
	return out
}

func (s *Service) IssueExtensionToken(ctx context.Context, u *User, deviceLabel, browser string, scopes []string) (string, time.Time, error) {
	// Caller-supplied scopes are ignored: the role is the source of truth.
	scopes = ExtensionScopesForRole(u.Role)
	tok := security.NewOpaqueToken("usext")
	expires := time.Now().UTC().Add(s.cfg.ExtTokenTTL)
	raw, _ := json.Marshal(scopes)
	_, err := s.db.ExecContext(ctx, `INSERT INTO extension_tokens
		(id, tenant_id, user_id, token_hash, device_label, browser, scopes, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(3))`,
		ids.New(), u.TenantID, u.ID, tok.Hash, truncate(deviceLabel, 120), truncate(browser, 120), string(raw), expires)
	if err != nil {
		return "", time.Time{}, err
	}
	return tok.Value, expires, nil
}

type ExtensionTokenInfo struct {
	ID          string     `json:"id"`
	DeviceLabel string     `json:"device_label"`
	Browser     string     `json:"browser"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   time.Time  `json:"expires_at"`
	LastSeenAt  *time.Time `json:"last_seen_at,omitempty"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
}

func (s *Service) ListExtensionTokens(ctx context.Context, tenantID, userID string) ([]ExtensionTokenInfo, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, device_label, browser, created_at, expires_at, last_seen_at, revoked_at
		FROM extension_tokens WHERE tenant_id=? AND user_id=? ORDER BY created_at DESC LIMIT 50`, tenantID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ExtensionTokenInfo{}
	for rows.Next() {
		var x ExtensionTokenInfo
		var seen, revoked sql.NullTime
		if err := rows.Scan(&x.ID, &x.DeviceLabel, &x.Browser, &x.CreatedAt, &x.ExpiresAt, &seen, &revoked); err != nil {
			return nil, err
		}
		if seen.Valid {
			t := seen.Time
			x.LastSeenAt = &t
		}
		if revoked.Valid {
			t := revoked.Time
			x.RevokedAt = &t
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Service) RevokeExtensionToken(ctx context.Context, tenantID, userID, id string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE extension_tokens SET revoked_at = UTC_TIMESTAMP(3)
		WHERE id=? AND tenant_id=? AND user_id=? AND revoked_at IS NULL`, id, tenantID, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apperr.ErrNotFound
	}
	return nil
}

func runTx(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		}
	}()
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
