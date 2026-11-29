// Package auth implements tenant registration, sessions, users and invitations.
package auth

import (
	"time"

	"universalscraper/internal/billing"
)

const (
	RoleOwner         = "owner"
	RoleAdmin         = "admin"
	RoleManager       = "manager"
	RoleAnalyst       = "analyst"
	RoleViewer        = "viewer"
	RolePlatformAdmin = "platform_admin"
)

var tenantRoles = map[string]bool{RoleOwner: true, RoleAdmin: true, RoleManager: true, RoleAnalyst: true, RoleViewer: true}

// RolesAllowedForInvite lists roles an administrator may assign.
var RolesAllowedForInvite = []string{RoleAdmin, RoleManager, RoleAnalyst, RoleViewer}

// ScopesForTenantRole maps interactive roles to credential scopes used by API
// keys and extension tokens issued on behalf of that user.
var ScopesForTenantRole = map[string][]string{
	RoleOwner:   {"*"},
	RoleAdmin:   {"*"},
	RoleManager: {"products:read", "products:write", "extractions:read", "extractions:write", "sources:read", "sources:write", "analytics:read", "imports:read", "imports:write", "exports:read", "exports:write", "commerce:read", "commerce:write", "extension:heartbeat"},
	RoleAnalyst: {"products:read", "extractions:read", "extractions:write", "sources:read", "analytics:read", "imports:read", "exports:read", "exports:write", "commerce:read", "extension:heartbeat"},
	RoleViewer:  {"products:read", "extractions:read", "sources:read", "analytics:read", "exports:read", "commerce:read", "extension:heartbeat"},
}

type User struct {
	ID            string     `json:"id"`
	TenantID      string     `json:"tenant_id"`
	Email         string     `json:"email"`
	PasswordHash  string     `json:"-"`
	Name          string     `json:"name"`
	Role          string     `json:"role"`
	PlatformAdmin bool       `json:"platform_admin"`
	Status        string     `json:"status"`
	TOTPEnabled   bool       `json:"totp_enabled"`
	EmailVerified *time.Time `json:"email_verified_at,omitempty"`
	LastLoginAt   *time.Time `json:"last_login_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

type PublicUser struct {
	ID            string     `json:"id"`
	Email         string     `json:"email"`
	Name          string     `json:"name"`
	Role          string     `json:"role"`
	PlatformAdmin bool       `json:"platform_admin"`
	Status        string     `json:"status"`
	TOTPEnabled   bool       `json:"totp_enabled"`
	EmailVerified bool       `json:"email_verified"`
	LastLoginAt   *time.Time `json:"last_login_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

func (u *User) Public() PublicUser {
	return PublicUser{ID: u.ID, Email: u.Email, Name: u.Name, Role: u.Role,
		PlatformAdmin: u.PlatformAdmin, Status: u.Status, TOTPEnabled: u.TOTPEnabled,
		EmailVerified: u.EmailVerified != nil,
		LastLoginAt:   u.LastLoginAt, CreatedAt: u.CreatedAt}
}

type Tenant struct {
	ID                  string     `json:"id"`
	Name                string     `json:"name"`
	Slug                string     `json:"slug"`
	LegalName           string     `json:"legal_name,omitempty"`
	TaxID               string     `json:"tax_id,omitempty"`
	Phone               string     `json:"phone,omitempty"`
	Address             string     `json:"address,omitempty"`
	LogoURL             string     `json:"logo_url,omitempty"`
	Plan                string     `json:"plan"`
	Status              string     `json:"status"`
	Currency            string     `json:"currency"`
	Timezone            string     `json:"timezone"`
	OnboardingStep      string     `json:"onboarding_step"`
	OnboardingCompleted *time.Time `json:"onboarding_completed_at,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

type Session struct {
	AccessToken  string                `json:"access_token"`
	TokenType    string                `json:"token_type"`
	ExpiresIn    int                   `json:"expires_in"`
	RefreshToken string                `json:"refresh_token,omitempty"`
	User         PublicUser            `json:"user"`
	Tenant       Tenant                `json:"tenant"`
	Entitlements *billing.Entitlements `json:"entitlements"`
}

type RegisterInput struct {
	OrganizationName string `json:"organization_name"`
	Name             string `json:"name"`
	Email            string `json:"email"`
	Password         string `json:"password"`
	Timezone         string `json:"timezone,omitempty"`
}

type LoginInput struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	TOTPCode string `json:"totp_code,omitempty"`
}

type RefreshInput struct {
	RefreshToken string `json:"refresh_token"`
}

type ChangePasswordInput struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

type ForgotPasswordInput struct {
	Email string `json:"email"`
}

type ResetPasswordInput struct {
	Token       string `json:"token"`
	NewPassword string `json:"new_password"`
}

type VerifyEmailInput struct {
	Token string `json:"token"`
}

// RecoveryResult reports whether an email was actually delivered. Reset links
// are only ever returned to the caller outside production (see handler).
type RecoveryResult struct {
	EmailSent bool
	Link      string
}

type InviteInput struct {
	Email string `json:"email"`
	Role  string `json:"role"`
}

type AcceptInviteInput struct {
	Token    string `json:"token"`
	Name     string `json:"name"`
	Password string `json:"password"`
}

type UpdateUserInput struct {
	Name   *string `json:"name,omitempty"`
	Role   *string `json:"role,omitempty"`
	Status *string `json:"status,omitempty"`
}

type Invitation struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	ExpiresAt time.Time `json:"expires_at"`
	CreatedAt time.Time `json:"created_at"`
}
