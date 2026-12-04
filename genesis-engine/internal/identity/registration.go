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

var ErrInvalidVerification = errors.New("invalid or expired verification token")
var ErrRegistrationUnavailable = errors.New("registration unavailable")

const VerificationTokenLifetime = 30 * time.Minute

func (s *Store) StartRegistration(ctx context.Context, email, password string) (string, error) {
	email = strings.TrimSpace(email)
	key, err := emailKey(email)
	if err != nil {
		return "", err
	}
	if err := validatePassword(password); err != nil {
		return "", err
	}
	phc, err := hashPassword(password)
	if err != nil {
		return "", err
	}
	token, err := newOpaqueToken(32)
	if err != nil {
		return "", err
	}
	tokenHash := sha256.Sum256([]byte(token))
	var existing int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE email_key=?`, key).Scan(&existing); err != nil {
		return "", fmt.Errorf("check registration account: %w", err)
	}
	if existing > 0 {
		return "", ErrRegistrationUnavailable
	}
	id, err := randomID("pending_")
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	_, err = s.db.ExecContext(ctx, `INSERT INTO pending_registrations(id, email, email_key, password_phc_hash, verification_token_hash, expires_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(email_key) DO UPDATE SET id=excluded.id, email=excluded.email, password_phc_hash=excluded.password_phc_hash, verification_token_hash=excluded.verification_token_hash, expires_at=excluded.expires_at, created_at=excluded.created_at`, id, email, key, phc, tokenHash[:], formatTime(now.Add(VerificationTokenLifetime)), formatTime(now))
	if err != nil {
		return "", fmt.Errorf("save pending registration: %w", err)
	}
	return token, nil
}

func (s *Store) CompleteRegistration(ctx context.Context, token string) (User, error) {
	if len(token) != 43 {
		return User{}, ErrInvalidVerification
	}
	tokenHash := sha256.Sum256([]byte(token))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, fmt.Errorf("begin registration verification: %w", err)
	}
	var email, emailKeyValue, phc, expiresText string
	if err := tx.QueryRowContext(ctx, `SELECT email, email_key, password_phc_hash, expires_at FROM pending_registrations WHERE verification_token_hash=?`, tokenHash[:]).Scan(&email, &emailKeyValue, &phc, &expiresText); err != nil {
		_ = tx.Rollback()
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrInvalidVerification
		}
		return User{}, fmt.Errorf("read pending registration: %w", err)
	}
	expires, err := time.Parse(time.RFC3339Nano, expiresText)
	if err != nil || !time.Now().UTC().Before(expires) || !strings.HasPrefix(phc, "$argon2id$") {
		_ = tx.Rollback()
		return User{}, ErrInvalidVerification
	}
	id, err := randomID("user_")
	if err != nil {
		_ = tx.Rollback()
		return User{}, fmt.Errorf("generate account ID: %w", err)
	}
	now := formatTime(time.Now().UTC())
	if _, err := tx.ExecContext(ctx, `INSERT INTO users(id, email, email_key, email_verified_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`, id, email, emailKeyValue, now, now, now); err != nil {
		_ = tx.Rollback()
		return User{}, fmt.Errorf("create verified account: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO password_credentials(user_id, phc_hash, updated_at) VALUES (?, ?, ?)`, id, phc, now); err != nil {
		_ = tx.Rollback()
		return User{}, fmt.Errorf("save verified account password: %w", err)
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM pending_registrations WHERE verification_token_hash=?`, tokenHash[:])
	if err != nil {
		_ = tx.Rollback()
		return User{}, fmt.Errorf("consume registration token: %w", err)
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		_ = tx.Rollback()
		if err != nil {
			return User{}, fmt.Errorf("consume registration result: %w", err)
		}
		return User{}, ErrInvalidVerification
	}
	if err := tx.Commit(); err != nil {
		return User{}, fmt.Errorf("commit verified registration: %w", err)
	}
	return User{ID: id, Email: email}, nil
}
