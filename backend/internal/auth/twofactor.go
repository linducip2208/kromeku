package auth

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"universalscraper/internal/apperr"
	"universalscraper/internal/ids"
	"universalscraper/internal/security"
)

type TwoFactorStatus struct {
	Enabled                bool `json:"enabled"`
	RecoveryCodesRemaining int  `json:"recovery_codes_remaining"`
}

// TwoFactorStatus reports whether TOTP is active and how many recovery codes remain.
func (s *Service) TwoFactorStatus(ctx context.Context, userID string) (*TwoFactorStatus, error) {
	var enabled bool
	if err := s.db.QueryRowContext(ctx, `SELECT totp_enabled FROM users WHERE id=?`, userID).Scan(&enabled); err != nil {
		return nil, apperr.ErrNotFound
	}
	var remaining int
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_recovery_codes WHERE user_id=? AND used_at IS NULL`, userID).Scan(&remaining)
	return &TwoFactorStatus{Enabled: enabled, RecoveryCodesRemaining: remaining}, nil
}

// SetupTwoFactor generates a pending secret. TOTP is not enabled until the
// user proves possession with a valid code.
func (s *Service) SetupTwoFactor(ctx context.Context, u *User) (string, string, error) {
	if s.cipher == nil {
		return "", "", apperr.New(http.StatusInternalServerError, "encryption_unavailable", "Credential encryption is not configured")
	}
	var enabled bool
	if err := s.db.QueryRowContext(ctx, `SELECT totp_enabled FROM users WHERE id=?`, u.ID).Scan(&enabled); err != nil {
		return "", "", apperr.ErrNotFound
	}
	if enabled {
		return "", "", apperr.New(http.StatusConflict, "totp_already_enabled", "Two-factor authentication is already enabled")
	}
	secret, err := security.GenerateTOTPSecret()
	if err != nil {
		return "", "", err
	}
	encrypted, err := s.cipher.Encrypt([]byte(secret))
	if err != nil {
		return "", "", err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE users SET totp_secret=?, totp_enabled=0, updated_at=UTC_TIMESTAMP(3) WHERE id=?`, encrypted, u.ID); err != nil {
		return "", "", err
	}
	return secret, security.OTPAuthURL("Universal Scraper", u.Email, secret), nil
}

// EnableTwoFactor verifies the pending secret and returns recovery codes once.
func (s *Service) EnableTwoFactor(ctx context.Context, u *User, code string) ([]string, error) {
	secret, err := s.loadTOTPSecret(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, apperr.New(http.StatusBadRequest, "totp_not_setup", "Start two-factor setup first")
	}
	if !security.VerifyTOTP(secret, code, time.Now().UTC(), 1) {
		return nil, apperr.New(http.StatusUnauthorized, "invalid_totp", "Invalid two-factor code")
	}
	codes := make([]string, 0, 8)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE users SET totp_enabled=1, updated_at=UTC_TIMESTAMP(3) WHERE id=?`, u.ID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_recovery_codes WHERE user_id=?`, u.ID); err != nil {
		return nil, err
	}
	for i := 0; i < 8; i++ {
		code := security.NewRecoveryCode()
		codes = append(codes, code)
		if _, err := tx.ExecContext(ctx, `INSERT INTO user_recovery_codes (id, tenant_id, user_id, code_hash, created_at)
			VALUES (?,?,?,?,UTC_TIMESTAMP(3))`, ids.New(), u.TenantID, u.ID, security.HashToken(strings.ToUpper(code))); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return codes, nil
}

// DisableTwoFactor requires both the password and a current TOTP/recovery code.
func (s *Service) DisableTwoFactor(ctx context.Context, u *User, password, code string) error {
	if !security.VerifyPassword(u.PasswordHash, password) {
		return apperr.InvalidField("password", "password is incorrect")
	}
	ok, err := s.verifySecondFactor(ctx, u, code)
	if err != nil {
		return err
	}
	if !ok {
		return apperr.New(http.StatusUnauthorized, "invalid_totp", "Invalid two-factor code")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE users SET totp_secret=NULL, totp_enabled=0, updated_at=UTC_TIMESTAMP(3) WHERE id=?`, u.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_recovery_codes WHERE user_id=?`, u.ID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) loadTOTPSecret(ctx context.Context, userID string) (string, error) {
	var encrypted []byte
	if err := s.db.QueryRowContext(ctx, `SELECT totp_secret FROM users WHERE id=?`, userID).Scan(&encrypted); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", apperr.ErrNotFound
		}
		return "", err
	}
	if len(encrypted) == 0 || s.cipher == nil {
		return "", nil
	}
	plain, err := s.cipher.Decrypt(encrypted)
	if err != nil {
		s.log.Error("totp secret decrypt failed", "user", userID, "error", err)
		return "", apperr.New(http.StatusInternalServerError, "totp_unavailable", "Two-factor secret cannot be read")
	}
	return string(plain), nil
}

// verifySecondFactor accepts a TOTP code or a single-use recovery code.
func (s *Service) verifySecondFactor(ctx context.Context, u *User, code string) (bool, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return false, nil
	}
	secret, err := s.loadTOTPSecret(ctx, u.ID)
	if err != nil {
		return false, err
	}
	if secret != "" && security.VerifyTOTP(secret, code, time.Now().UTC(), 1) {
		return true, nil
	}
	hash := security.HashToken(strings.ToUpper(code))
	res, err := s.db.ExecContext(ctx, `UPDATE user_recovery_codes SET used_at=UTC_TIMESTAMP(3)
		WHERE user_id=? AND code_hash=? AND used_at IS NULL`, u.ID, hash)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return true, nil
	}
	return false, nil
}
