package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"universalscraper/internal/identity"
)

type Repo struct{ db *sql.DB }

func NewRepo(db *sql.DB) *Repo { return &Repo{db: db} }

const userCols = `id, tenant_id, email, password_hash, name, role, platform_admin, status, email_verified_at, totp_enabled, last_login_at, created_at, updated_at`

func scanUser(s interface{ Scan(...any) error }) (*User, error) {
	var u User
	var last, verified sql.NullTime
	err := s.Scan(&u.ID, &u.TenantID, &u.Email, &u.PasswordHash, &u.Name, &u.Role, &u.PlatformAdmin,
		&u.Status, &verified, &u.TOTPEnabled, &last, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if last.Valid {
		t := last.Time
		u.LastLoginAt = &t
	}
	if verified.Valid {
		t := verified.Time
		u.EmailVerified = &t
	}
	return &u, nil
}

func (r *Repo) UserByEmail(ctx context.Context, email string) (*User, error) {
	row := r.db.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE email = ?`, strings.ToLower(strings.TrimSpace(email)))
	return scanUser(row)
}

func (r *Repo) UserByID(ctx context.Context, id string) (*User, error) {
	row := r.db.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id)
	return scanUser(row)
}

func (r *Repo) Users(ctx context.Context, tenantID string) ([]User, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+userCols+` FROM users WHERE tenant_id = ? ORDER BY created_at ASC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

const tenantCols = `id, name, slug, COALESCE(legal_name,''), COALESCE(tax_id,''), COALESCE(phone,''),
	COALESCE(address,''), COALESCE(logo_url,''), plan, status, currency, timezone,
	onboarding_step, onboarding_completed_at, created_at, updated_at`

func scanTenant(s interface{ Scan(...any) error }) (*Tenant, error) {
	var t Tenant
	var completed sql.NullTime
	if err := s.Scan(&t.ID, &t.Name, &t.Slug, &t.LegalName, &t.TaxID, &t.Phone, &t.Address, &t.LogoURL,
		&t.Plan, &t.Status, &t.Currency, &t.Timezone, &t.OnboardingStep, &completed, &t.CreatedAt, &t.UpdatedAt); err != nil {
		return nil, err
	}
	if completed.Valid {
		x := completed.Time
		t.OnboardingCompleted = &x
	}
	return &t, nil
}

func (r *Repo) TenantByID(ctx context.Context, id string) (*Tenant, error) {
	return scanTenant(r.db.QueryRowContext(ctx, `SELECT `+tenantCols+` FROM tenants WHERE id = ?`, id))
}

func (r *Repo) TenantBySlug(ctx context.Context, slug string) (*Tenant, error) {
	return scanTenant(r.db.QueryRowContext(ctx, `SELECT `+tenantCols+` FROM tenants WHERE slug = ?`, slug))
}

func (r *Repo) SlugExists(ctx context.Context, slug string) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tenants WHERE slug = ?`, slug).Scan(&n)
	return n > 0, err
}

func (r *Repo) InsertTenant(ctx context.Context, tx *sql.Tx, t *Tenant) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO tenants
		(id, name, legal_name, slug, plan, status, currency, timezone, onboarding_step, created_at, updated_at)
		VALUES (?, ?, NULLIF(?,''), ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.Name, t.LegalName, t.Slug, t.Plan, t.Status, t.Currency, t.Timezone, t.OnboardingStep, t.CreatedAt, t.UpdatedAt)
	return err
}

func (r *Repo) UpdateTenantProfile(ctx context.Context, t *Tenant) error {
	_, err := r.db.ExecContext(ctx, `UPDATE tenants SET name=?, legal_name=NULLIF(?,''), tax_id=NULLIF(?,''),
		phone=NULLIF(?,''), address=NULLIF(?,''), logo_url=NULLIF(?,''), currency=?, timezone=?, updated_at=UTC_TIMESTAMP(3)
		WHERE id = ?`, t.Name, t.LegalName, t.TaxID, t.Phone, t.Address, t.LogoURL, t.Currency, t.Timezone, t.ID)
	return err
}

func (r *Repo) SetOnboardingStep(ctx context.Context, tenantID, step string, completed bool) error {
	if completed {
		_, err := r.db.ExecContext(ctx, `UPDATE tenants SET onboarding_step=?, onboarding_completed_at=UTC_TIMESTAMP(3), updated_at=UTC_TIMESTAMP(3) WHERE id=?`, step, tenantID)
		return err
	}
	_, err := r.db.ExecContext(ctx, `UPDATE tenants SET onboarding_step=?, updated_at=UTC_TIMESTAMP(3) WHERE id=?`, step, tenantID)
	return err
}

func (r *Repo) InsertUser(ctx context.Context, tx *sql.Tx, u *User) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO users
		(id, tenant_id, email, password_hash, name, role, platform_admin, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.TenantID, u.Email, u.PasswordHash, u.Name, u.Role, u.PlatformAdmin, u.Status, u.CreatedAt, u.UpdatedAt)
	return err
}

func (r *Repo) UpdateUserFields(ctx context.Context, tenantID, userID string, name, role, status *string) error {
	sets := []string{}
	args := []any{}
	if name != nil {
		sets = append(sets, "name = ?")
		args = append(args, *name)
	}
	if role != nil {
		sets = append(sets, "role = ?")
		args = append(args, *role)
	}
	if status != nil {
		sets = append(sets, "status = ?")
		args = append(args, *status)
	}
	if len(sets) == 0 {
		return nil
	}
	sets = append(sets, "updated_at = UTC_TIMESTAMP(3)")
	args = append(args, tenantID, userID)
	_, err := r.db.ExecContext(ctx, `UPDATE users SET `+strings.Join(sets, ", ")+` WHERE tenant_id = ? AND id = ?`, args...) // #nosec G202 -- sets are "col = ?" fragments; values are bound
	return err
}

func (r *Repo) UpdatePassword(ctx context.Context, userID, hash string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE users SET password_hash = ?, updated_at = UTC_TIMESTAMP(3) WHERE id = ?`, hash, userID)
	return err
}

func (r *Repo) TouchLogin(ctx context.Context, userID string) {
	_, _ = r.db.ExecContext(ctx, `UPDATE users SET last_login_at = UTC_TIMESTAMP(3) WHERE id = ?`, userID)
}

func (r *Repo) CountOwners(ctx context.Context, tenantID string) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE tenant_id=? AND role='owner' AND status='active'`, tenantID).Scan(&n)
	return n, err
}

func (r *Repo) CountUsers(ctx context.Context, tenantID string) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE tenant_id=? AND status='active'`, tenantID).Scan(&n)
	return n, err
}

// ------------------------------------------------------------ refresh tokens

func (r *Repo) InsertRefresh(ctx context.Context, tx *sql.Tx, id, tenantID, userID, hash string, expires time.Time, ua, ip string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO refresh_tokens (id, tenant_id, user_id, token_hash, expires_at, user_agent, ip, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(3))`, id, tenantID, userID, hash, expires, truncate(ua, 255), ip)
	return err
}

type refreshRow struct {
	ID        string
	TenantID  string
	UserID    string
	ExpiresAt time.Time
	RevokedAt sql.NullTime
}

func (r *Repo) RefreshByHash(ctx context.Context, hash string) (*refreshRow, error) {
	var x refreshRow
	err := r.db.QueryRowContext(ctx, `SELECT id, tenant_id, user_id, expires_at, revoked_at FROM refresh_tokens WHERE token_hash = ?`, hash).
		Scan(&x.ID, &x.TenantID, &x.UserID, &x.ExpiresAt, &x.RevokedAt)
	return &x, err
}

func (r *Repo) RevokeRefresh(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `UPDATE refresh_tokens SET revoked_at = UTC_TIMESTAMP(3) WHERE id = ? AND revoked_at IS NULL`, id)
	return err
}

func (r *Repo) RevokeAllRefresh(ctx context.Context, userID string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE refresh_tokens SET revoked_at = UTC_TIMESTAMP(3) WHERE user_id = ? AND revoked_at IS NULL`, userID)
	return err
}

// --------------------------------------------------------- machine credentials

func (r *Repo) APIKeyByPrefix(ctx context.Context, prefix string) (id, tenantID, userID, hash string, scopes []byte, expires, revoked sql.NullTime, lastUsed sql.NullTime, err error) {
	err = r.db.QueryRowContext(ctx, `SELECT id, tenant_id, user_id, key_hash, scopes, expires_at, revoked_at, last_used_at
		FROM api_keys WHERE prefix = ?`, prefix).Scan(&id, &tenantID, &userID, &hash, &scopes, &expires, &revoked, &lastUsed)
	return
}

func (r *Repo) TouchAPIKey(ctx context.Context, id string) {
	_, _ = r.db.ExecContext(ctx, `UPDATE api_keys SET last_used_at = UTC_TIMESTAMP(3) WHERE id = ?`, id)
}

func (r *Repo) ExtensionTokenByHash(ctx context.Context, tokenHash string) (id, tenantID, userID, hash string, scopes []byte, expires, revoked, lastSeen sql.NullTime, err error) {
	err = r.db.QueryRowContext(ctx, `SELECT id, tenant_id, user_id, token_hash, scopes, expires_at, revoked_at, last_seen_at
		FROM extension_tokens WHERE token_hash = ?`, tokenHash).Scan(&id, &tenantID, &userID, &hash, &scopes, &expires, &revoked, &lastSeen)
	return
}

func (r *Repo) TouchExtensionToken(ctx context.Context, id string) {
	_, _ = r.db.ExecContext(ctx, `UPDATE extension_tokens SET last_seen_at = UTC_TIMESTAMP(3) WHERE id = ?`, id)
}

// ---------------------------------------------------------------- invitations

func (r *Repo) InsertInvite(ctx context.Context, id, tenantID, email, role, hash string, invitedBy string, expires time.Time) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO tenant_invitations
		(id, tenant_id, email, role, token_hash, invited_by, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(3))`, id, tenantID, email, role, hash, invitedBy, expires)
	return err
}

type inviteRow struct {
	ID        string
	TenantID  string
	Email     string
	Role      string
	ExpiresAt time.Time
	Accepted  sql.NullTime
	Revoked   sql.NullTime
}

func (r *Repo) InviteByHash(ctx context.Context, tx *sql.Tx, hash string) (*inviteRow, error) {
	var x inviteRow
	err := tx.QueryRowContext(ctx, `SELECT id, tenant_id, email, role, expires_at, accepted_at, revoked_at
		FROM tenant_invitations WHERE token_hash = ? FOR UPDATE`, hash).
		Scan(&x.ID, &x.TenantID, &x.Email, &x.Role, &x.ExpiresAt, &x.Accepted, &x.Revoked)
	return &x, err
}

func (r *Repo) AcceptInvite(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `UPDATE tenant_invitations SET accepted_at = UTC_TIMESTAMP(3) WHERE id = ?`, id)
	return err
}

func (r *Repo) RevokeInvite(ctx context.Context, tenantID, id string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE tenant_invitations SET revoked_at = UTC_TIMESTAMP(3) WHERE tenant_id=? AND id=? AND accepted_at IS NULL`, tenantID, id)
	return err
}

func (r *Repo) Invites(ctx context.Context, tenantID string) ([]Invitation, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, email, role, expires_at, created_at FROM tenant_invitations
		WHERE tenant_id=? AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > UTC_TIMESTAMP(3)
		ORDER BY created_at DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Invitation{}
	for rows.Next() {
		var i Invitation
		if err := rows.Scan(&i.ID, &i.Email, &i.Role, &i.ExpiresAt, &i.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// EmailTaken reports whether a user with the email exists (case-insensitive).
func (r *Repo) EmailTaken(ctx context.Context, email string) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE email = ?`, strings.ToLower(email)).Scan(&n)
	return n > 0, err
}

// PrincipalForUser builds a principal for an authenticated interactive user.
func PrincipalForUser(u *User) *identity.Principal {
	scopes := []string{"*"}
	if s, ok := ScopesForTenantRole[u.Role]; ok {
		scopes = s
	}
	if u.PlatformAdmin {
		scopes = []string{"*"}
	}
	return &identity.Principal{
		UserID: u.ID, TenantID: u.TenantID, Email: u.Email, Name: u.Name,
		Role: u.Role, Scopes: scopes, ActorType: "user",
	}
}

func IsNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

func wrapErr(op string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", op, err)
}
