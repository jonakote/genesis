package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"time"
)

var ErrInvalidSession = errors.New("invalid or expired session")

const (
	DefaultIdleSessionLifetime     = 12 * time.Hour
	DefaultAbsoluteSessionLifetime = 30 * 24 * time.Hour
)

// SessionCredentials contains raw credentials once; only hashes are persisted.
type SessionCredentials struct {
	Token     string
	CSRFToken string
}

func (s *Store) CreateSession(ctx context.Context, userID string, idleLifetime, absoluteLifetime time.Duration) (SessionCredentials, error) {
	if idleLifetime <= 0 || absoluteLifetime <= 0 || idleLifetime > absoluteLifetime || absoluteLifetime > DefaultAbsoluteSessionLifetime {
		return SessionCredentials{}, errors.New("invalid session lifetime")
	}
	var verified, disabled sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT email_verified_at, disabled_at FROM users WHERE id = ?`, userID).Scan(&verified, &disabled); errors.Is(err, sql.ErrNoRows) {
		return SessionCredentials{}, ErrNotFound
	} else if err != nil {
		return SessionCredentials{}, fmt.Errorf("check session user: %w", err)
	}
	if !verified.Valid || disabled.Valid {
		return SessionCredentials{}, ErrInvalidCredentials
	}
	token, err := newOpaqueToken(32)
	if err != nil {
		return SessionCredentials{}, err
	}
	csrf, err := newOpaqueToken(32)
	if err != nil {
		return SessionCredentials{}, err
	}
	now := time.Now().UTC()
	absoluteExpiry := now.Add(absoluteLifetime)
	idleExpiry := now.Add(idleLifetime)
	if idleExpiry.After(absoluteExpiry) {
		idleExpiry = absoluteExpiry
	}
	tokenHash := sha256.Sum256([]byte(token))
	csrfHash := sha256.Sum256([]byte(csrf))
	_, err = s.db.ExecContext(ctx, `INSERT INTO web_sessions(token_hash, user_id, csrf_hash, created_at, last_seen_at, idle_expires_at, absolute_expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)`, tokenHash[:], userID, csrfHash[:], formatTime(now), formatTime(now), formatTime(idleExpiry), formatTime(absoluteExpiry))
	if err != nil {
		return SessionCredentials{}, fmt.Errorf("create browser session: %w", err)
	}
	return SessionCredentials{Token: token, CSRFToken: csrf}, nil
}

func (s *Store) ResolveSession(ctx context.Context, token string) (User, error) {
	if len(token) < 40 || len(token) > 256 {
		return User{}, ErrInvalidSession
	}
	hash := sha256.Sum256([]byte(token))
	var user User
	var lastSeenText, idleText, absoluteText string
	var disabled sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT u.id, u.email, u.disabled_at, w.last_seen_at, w.idle_expires_at, w.absolute_expires_at FROM web_sessions w JOIN users u ON u.id = w.user_id WHERE w.token_hash = ? AND w.revoked_at IS NULL`, hash[:]).Scan(&user.ID, &user.Email, &disabled, &lastSeenText, &idleText, &absoluteText)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrInvalidSession
	}
	if err != nil {
		return User{}, fmt.Errorf("resolve browser session: %w", err)
	}
	lastSeen, err := time.Parse(time.RFC3339Nano, lastSeenText)
	if err != nil {
		return User{}, ErrInvalidSession
	}
	idleExpiry, err := time.Parse(time.RFC3339Nano, idleText)
	if err != nil {
		return User{}, ErrInvalidSession
	}
	absoluteExpiry, err := time.Parse(time.RFC3339Nano, absoluteText)
	if err != nil {
		return User{}, ErrInvalidSession
	}
	now := time.Now().UTC()
	if disabled.Valid || !now.Before(idleExpiry) || !now.Before(absoluteExpiry) {
		_, _ = s.db.ExecContext(ctx, `UPDATE web_sessions SET revoked_at = ? WHERE token_hash = ? AND revoked_at IS NULL`, formatTime(now), hash[:])
		return User{}, ErrInvalidSession
	}
	idleLifetime := idleExpiry.Sub(lastSeen)
	if idleLifetime <= 0 {
		return User{}, ErrInvalidSession
	}
	nextIdle := now.Add(idleLifetime)
	if nextIdle.After(absoluteExpiry) {
		nextIdle = absoluteExpiry
	}
	_, err = s.db.ExecContext(ctx, `UPDATE web_sessions SET last_seen_at = ?, idle_expires_at = ? WHERE token_hash = ? AND revoked_at IS NULL`, formatTime(now), formatTime(nextIdle), hash[:])
	if err != nil {
		return User{}, fmt.Errorf("refresh browser session: %w", err)
	}
	return user, nil
}

func (s *Store) CheckCSRF(ctx context.Context, sessionToken, submitted string) error {
	if len(sessionToken) < 40 || len(sessionToken) > 256 || len(submitted) < 40 || len(submitted) > 256 {
		return ErrInvalidSession
	}
	sessionHash := sha256.Sum256([]byte(sessionToken))
	csrfHash := sha256.Sum256([]byte(submitted))
	var stored []byte
	var idleText, absoluteText string
	err := s.db.QueryRowContext(ctx, `SELECT csrf_hash, idle_expires_at, absolute_expires_at FROM web_sessions WHERE token_hash = ? AND revoked_at IS NULL`, sessionHash[:]).Scan(&stored, &idleText, &absoluteText)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInvalidSession
	}
	if err != nil {
		return fmt.Errorf("load CSRF session: %w", err)
	}
	now := time.Now().UTC()
	idleExpiry, idleErr := time.Parse(time.RFC3339Nano, idleText)
	absoluteExpiry, absoluteErr := time.Parse(time.RFC3339Nano, absoluteText)
	if idleErr != nil || absoluteErr != nil || !now.Before(idleExpiry) || !now.Before(absoluteExpiry) || len(stored) != len(csrfHash) || subtle.ConstantTimeCompare(stored, csrfHash[:]) != 1 {
		return ErrInvalidSession
	}
	return nil
}

func (s *Store) RevokeSession(ctx context.Context, token string) error {
	if len(token) < 40 || len(token) > 256 {
		return ErrInvalidSession
	}
	hash := sha256.Sum256([]byte(token))
	_, err := s.db.ExecContext(ctx, `UPDATE web_sessions SET revoked_at = ? WHERE token_hash = ? AND revoked_at IS NULL`, formatTime(time.Now().UTC()), hash[:])
	if err != nil {
		return fmt.Errorf("revoke browser session: %w", err)
	}
	return nil
}

func (s *Store) RevokeUserSessions(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE web_sessions SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL`, formatTime(time.Now().UTC()), userID)
	if err != nil {
		return fmt.Errorf("revoke account sessions: %w", err)
	}
	return nil
}

func newOpaqueToken(size int) (string, error) {
	value := make([]byte, size)
	if _, err := rand.Read(value); err != nil {
		return "", fmt.Errorf("generate opaque token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}

func formatTime(value time.Time) string { return value.UTC().Format(time.RFC3339Nano) }
