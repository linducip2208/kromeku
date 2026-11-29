package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"net/http"
	"strings"
	"time"

	"universalscraper/internal/apperr"
	"universalscraper/internal/identity"
	"universalscraper/internal/ids"
	mailer "universalscraper/internal/mail"
	"universalscraper/internal/security"
)

// Password reset and email verification links carry 256 bits of entropy. Only
// the SHA-256 digest is persisted, so a database leak does not hand out usable
// links. Tokens are single use and expire quickly.
const (
	passwordResetTTL      = 30 * time.Minute
	emailVerificationTTL  = 48 * time.Hour
	recoveryTokenByteSize = 32
)

func newRecoveryToken(prefix string) (value, hash string, err error) {
	buf := make([]byte, recoveryTokenByteSize)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	value = prefix + "_" + base64.RawURLEncoding.EncodeToString(buf)
	return value, security.HashToken(value), nil
}

func (s *Service) resetLink(token string) string {
	return strings.TrimRight(s.cfg.PublicURL, "/") + "/reset-password?token=" + token
}

func (s *Service) verifyLink(token string) string {
	return strings.TrimRight(s.cfg.PublicURL, "/") + "/verify-email?token=" + token
}

// sendMail is best effort for account emails: a delivery failure never blocks
// the user-facing flow, but it is always logged and reported to the caller.
func (s *Service) sendMail(ctx context.Context, to, subject, body string) bool {
	if s.mailer == nil {
		return false
	}
	sendCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 12*time.Second)
	defer cancel()
	if err := s.mailer.Send(sendCtx, mailer.Message{To: to, Subject: subject, Body: body}); err != nil {
		s.log.Warn("transactional email failed", "error", err, "subject", subject)
		return false
	}
	return true
}

// ------------------------------------------------------------------ forgot --

// ForgotPassword always reports the same outcome so the endpoint cannot be used
// to enumerate accounts. Outside production the generated link is returned so a
// self-hosted operator can complete the flow without SMTP configured.
func (s *Service) ForgotPassword(ctx context.Context, in ForgotPasswordInput, ip string) (*RecoveryResult, error) {
	email := normalizeEmail(in.Email)
	if !validEmail(email) {
		// An invalid address can never match an account, so treat it uniformly.
		return &RecoveryResult{}, nil
	}
	if err := s.throttleWith("forgot|"+ip, 5, "rate_limited", "Too many password reset requests. Try again shortly."); err != nil {
		return nil, err
	}
	if err := s.sharedThrottle(ctx, s.sharedRecovery, "forgot:"+ip, "rate_limited", "Too many password reset requests. Try again shortly."); err != nil {
		return nil, err
	}
	result := &RecoveryResult{}
	u, err := s.repo.UserByEmail(ctx, email)
	if err != nil {
		if IsNoRows(err) {
			return result, nil
		}
		return nil, err
	}
	if u.Status != "active" {
		return result, nil
	}
	tok, hash, err := newRecoveryToken("upw")
	if err != nil {
		return nil, err
	}
	expires := time.Now().UTC().Add(passwordResetTTL)
	if err := s.repo.ReplacePasswordReset(ctx, ids.New(), u.TenantID, u.ID, hash, expires, ip); err != nil {
		return nil, err
	}
	link := s.resetLink(tok)
	body := "Hello " + u.Name + ",\n\n" +
		"We received a request to reset the password for your Universal Scraper account.\n\n" +
		"Reset it here (valid for 30 minutes, single use):\n" + link + "\n\n" +
		"If you did not request this, you can ignore this email. Your password stays unchanged.\n"
	result.EmailSent = s.sendMail(ctx, u.Email, "Reset your Universal Scraper password", body)
	result.Link = link
	return result, nil
}

// ResetPassword consumes a single-use token, sets the new password and revokes
// every existing session and extension credential for that user.
func (s *Service) ResetPassword(ctx context.Context, in ResetPasswordInput) (*User, error) {
	token := strings.TrimSpace(in.Token)
	if token == "" {
		return nil, apperr.InvalidField("token", "reset token is required")
	}
	if err := security.ValidatePassword(in.NewPassword); err != nil {
		return nil, apperr.InvalidField("new_password", err.Error())
	}
	hash, err := security.HashPassword(in.NewPassword)
	if err != nil {
		return nil, err
	}
	var user *User
	err = runTx(ctx, s.db, func(tx *sql.Tx) error {
		row, err := s.repo.PasswordResetByHash(ctx, tx, security.HashToken(token))
		if err != nil {
			return apperr.New(http.StatusBadRequest, "invalid_reset_token", "This reset link is invalid or has already been used")
		}
		if row.UsedAt.Valid || time.Now().UTC().After(row.ExpiresAt) {
			return apperr.New(http.StatusBadRequest, "invalid_reset_token", "This reset link is invalid or has already been used")
		}
		consumed, err := s.repo.ConsumePasswordReset(ctx, tx, row.ID)
		if err != nil {
			return err
		}
		if !consumed {
			return apperr.New(http.StatusBadRequest, "invalid_reset_token", "This reset link is invalid or has already been used")
		}
		if err := s.repo.UpdatePasswordTx(ctx, tx, row.UserID, hash); err != nil {
			return err
		}
		if err := s.repo.RevokeAllRefreshTx(ctx, tx, row.UserID); err != nil {
			return err
		}
		if err := s.repo.RevokeAllExtensionTokensTx(ctx, tx, row.UserID); err != nil {
			return err
		}
		u, err := s.repo.UserByIDTx(ctx, tx, row.UserID)
		if err != nil {
			return err
		}
		user = u
		return nil
	})
	if err != nil {
		return nil, err
	}
	return user, nil
}

// ---------------------------------------------------------- email verify --

// SendVerification issues a verification link for an unverified account.
func (s *Service) SendVerification(ctx context.Context, u *User) (*RecoveryResult, error) {
	result := &RecoveryResult{}
	if u.EmailVerified != nil {
		return result, nil
	}
	tok, hash, err := newRecoveryToken("uev")
	if err != nil {
		return nil, err
	}
	expires := time.Now().UTC().Add(emailVerificationTTL)
	if err := s.repo.ReplaceEmailVerification(ctx, ids.New(), u.TenantID, u.ID, hash, expires); err != nil {
		return nil, err
	}
	link := s.verifyLink(tok)
	body := "Hello " + u.Name + ",\n\n" +
		"Confirm this email address to finish setting up your Universal Scraper account.\n\n" +
		"Verify it here (valid for 48 hours):\n" + link + "\n\n" +
		"If you did not create this account, ignore this email.\n"
	result.EmailSent = s.sendMail(ctx, u.Email, "Verify your Universal Scraper email", body)
	result.Link = link
	return result, nil
}

// ResendVerification is the authenticated resend path.
func (s *Service) ResendVerification(ctx context.Context, p *identity.Principal) (*RecoveryResult, error) {
	u, err := s.repo.UserByID(ctx, p.UserID)
	if err != nil {
		return nil, apperr.ErrNotFound
	}
	return s.SendVerification(ctx, u)
}

// VerifyEmail consumes a verification token and stamps the account.
func (s *Service) VerifyEmail(ctx context.Context, token string) (*User, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, apperr.InvalidField("token", "verification token is required")
	}
	var user *User
	err := runTx(ctx, s.db, func(tx *sql.Tx) error {
		row, err := s.repo.EmailVerificationByHash(ctx, tx, security.HashToken(token))
		if err != nil {
			return apperr.New(http.StatusBadRequest, "invalid_verification_token", "This verification link is invalid or has already been used")
		}
		if row.UsedAt.Valid || time.Now().UTC().After(row.ExpiresAt) {
			return apperr.New(http.StatusBadRequest, "invalid_verification_token", "This verification link is invalid or has already been used")
		}
		consumed, err := s.repo.ConsumeEmailVerification(ctx, tx, row.ID)
		if err != nil {
			return err
		}
		if !consumed {
			return apperr.New(http.StatusBadRequest, "invalid_verification_token", "This verification link is invalid or has already been used")
		}
		if err := s.repo.MarkEmailVerifiedTx(ctx, tx, row.UserID); err != nil {
			return err
		}
		u, err := s.repo.UserByIDTx(ctx, tx, row.UserID)
		if err != nil {
			return err
		}
		user = u
		return nil
	})
	if err != nil {
		return nil, err
	}
	return user, nil
}

// ------------------------------------------------------------------- repo --

type recoveryRow struct {
	ID        string
	TenantID  string
	UserID    string
	ExpiresAt time.Time
	UsedAt    sql.NullTime
}

func (r *Repo) ReplacePasswordReset(ctx context.Context, id, tenantID, userID, hash string, expires time.Time, ip string) error {
	return runTx(ctx, r.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE password_reset_tokens SET used_at = UTC_TIMESTAMP(3)
			WHERE user_id = ? AND used_at IS NULL`, userID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO password_reset_tokens
			(id, tenant_id, user_id, token_hash, expires_at, requested_ip, created_at)
			VALUES (?, ?, ?, ?, ?, NULLIF(?,''), UTC_TIMESTAMP(3))`, id, tenantID, userID, hash, expires, ip)
		return err
	})
}

func (r *Repo) PasswordResetByHash(ctx context.Context, tx *sql.Tx, hash string) (*recoveryRow, error) {
	var row recoveryRow
	err := tx.QueryRowContext(ctx, `SELECT id, tenant_id, user_id, expires_at, used_at
		FROM password_reset_tokens WHERE token_hash = ? FOR UPDATE`, hash).
		Scan(&row.ID, &row.TenantID, &row.UserID, &row.ExpiresAt, &row.UsedAt)
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *Repo) ConsumePasswordReset(ctx context.Context, tx *sql.Tx, id string) (bool, error) {
	res, err := tx.ExecContext(ctx, `UPDATE password_reset_tokens SET used_at = UTC_TIMESTAMP(3)
		WHERE id = ? AND used_at IS NULL`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

func (r *Repo) ReplaceEmailVerification(ctx context.Context, id, tenantID, userID, hash string, expires time.Time) error {
	return runTx(ctx, r.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE email_verification_tokens SET used_at = UTC_TIMESTAMP(3)
			WHERE user_id = ? AND used_at IS NULL`, userID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO email_verification_tokens
			(id, tenant_id, user_id, token_hash, expires_at, created_at)
			VALUES (?, ?, ?, ?, ?, UTC_TIMESTAMP(3))`, id, tenantID, userID, hash, expires)
		return err
	})
}

func (r *Repo) EmailVerificationByHash(ctx context.Context, tx *sql.Tx, hash string) (*recoveryRow, error) {
	var row recoveryRow
	err := tx.QueryRowContext(ctx, `SELECT id, tenant_id, user_id, expires_at, used_at
		FROM email_verification_tokens WHERE token_hash = ? FOR UPDATE`, hash).
		Scan(&row.ID, &row.TenantID, &row.UserID, &row.ExpiresAt, &row.UsedAt)
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *Repo) ConsumeEmailVerification(ctx context.Context, tx *sql.Tx, id string) (bool, error) {
	res, err := tx.ExecContext(ctx, `UPDATE email_verification_tokens SET used_at = UTC_TIMESTAMP(3)
		WHERE id = ? AND used_at IS NULL`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

func (r *Repo) MarkEmailVerifiedTx(ctx context.Context, tx *sql.Tx, userID string) error {
	_, err := tx.ExecContext(ctx, `UPDATE users SET email_verified_at = UTC_TIMESTAMP(3), updated_at = UTC_TIMESTAMP(3)
		WHERE id = ?`, userID)
	return err
}

func (r *Repo) UpdatePasswordTx(ctx context.Context, tx *sql.Tx, userID, hash string) error {
	_, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ?, updated_at = UTC_TIMESTAMP(3) WHERE id = ?`, hash, userID)
	return err
}

func (r *Repo) RevokeAllRefreshTx(ctx context.Context, tx *sql.Tx, userID string) error {
	_, err := tx.ExecContext(ctx, `UPDATE refresh_tokens SET revoked_at = UTC_TIMESTAMP(3)
		WHERE user_id = ? AND revoked_at IS NULL`, userID)
	return err
}

func (r *Repo) RevokeAllExtensionTokensTx(ctx context.Context, tx *sql.Tx, userID string) error {
	_, err := tx.ExecContext(ctx, `UPDATE extension_tokens SET revoked_at = UTC_TIMESTAMP(3)
		WHERE user_id = ? AND revoked_at IS NULL`, userID)
	return err
}

func (r *Repo) UserByIDTx(ctx context.Context, tx *sql.Tx, id string) (*User, error) {
	return scanUser(tx.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id))
}
