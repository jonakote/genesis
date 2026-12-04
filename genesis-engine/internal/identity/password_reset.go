package identity

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const PasswordResetTokenLifetime = 30 * time.Minute

func (s *Store) StartPasswordReset(ctx context.Context, email string) (string, error) {
	key, err := emailKey(strings.TrimSpace(email))
	if err != nil {
		return "", ErrRegistrationUnavailable
	}
	var userID string
	var verified, disabled sql.NullString
	var credentials int
	err = s.db.QueryRowContext(ctx, `SELECT u.id, u.email_verified_at, u.disabled_at, (SELECT count(*) FROM password_credentials p WHERE p.user_id=u.id) FROM users u WHERE u.email_key=?`, key).Scan(&userID, &verified, &disabled, &credentials)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (!verified.Valid || disabled.Valid || credentials == 0)) {
		return "", ErrRegistrationUnavailable
	}
	if err != nil {
		return "", fmt.Errorf("lookup password reset account: %w", err)
	}
	token, err := newOpaqueToken(32)
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256([]byte(token))
	now := time.Now().UTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("begin password reset request: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE account_tokens SET consumed_at=? WHERE user_id=? AND purpose='password_reset' AND consumed_at IS NULL`, formatTime(now), userID); err != nil {
		_ = tx.Rollback()
		return "", fmt.Errorf("invalidate prior reset tokens: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO account_tokens(token_hash, user_id, purpose, expires_at, created_at) VALUES (?, ?, 'password_reset', ?, ?)`, hash[:], userID, formatTime(now.Add(PasswordResetTokenLifetime)), formatTime(now)); err != nil {
		_ = tx.Rollback()
		return "", fmt.Errorf("store password reset token: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("commit password reset request: %w", err)
	}
	return token, nil
}

func (s *Store) CompletePasswordReset(ctx context.Context, token, password string) error {
	if len(token) != 43 {
		return ErrInvalidVerification
	}
	if err := validatePassword(password); err != nil {
		return err
	}
	phc, err := hashPassword(password)
	if err != nil {
		return fmt.Errorf("hash replacement password: %w", err)
	}
	hash := sha256.Sum256([]byte(token))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin password reset: %w", err)
	}
	var userID, expiresText string
	if err := tx.QueryRowContext(ctx, `SELECT user_id, expires_at FROM account_tokens WHERE token_hash=? AND purpose='password_reset' AND consumed_at IS NULL`, hash[:]).Scan(&userID, &expiresText); err != nil {
		_ = tx.Rollback()
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInvalidVerification
		}
		return fmt.Errorf("read password reset token: %w", err)
	}
	expires, err := time.Parse(time.RFC3339Nano, expiresText)
	if err != nil || !time.Now().UTC().Before(expires) {
		_ = tx.Rollback()
		return ErrInvalidVerification
	}
	now := formatTime(time.Now().UTC())
	if _, err := tx.ExecContext(ctx, `INSERT INTO password_credentials(user_id, phc_hash, updated_at) VALUES (?, ?, ?) ON CONFLICT(user_id) DO UPDATE SET phc_hash=excluded.phc_hash, updated_at=excluded.updated_at`, userID, phc, now); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("replace password credential: %w", err)
	}
	result, err := tx.ExecContext(ctx, `UPDATE account_tokens SET consumed_at=? WHERE token_hash=? AND consumed_at IS NULL`, now, hash[:])
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("consume password reset token: %w", err)
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		_ = tx.Rollback()
		if err != nil {
			return fmt.Errorf("consume password reset result: %w", err)
		}
		return ErrInvalidVerification
	}
	if _, err := tx.ExecContext(ctx, `UPDATE web_sessions SET revoked_at=? WHERE user_id=? AND revoked_at IS NULL`, now, userID); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("revoke sessions after password reset: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit password reset: %w", err)
	}
	return nil
}
