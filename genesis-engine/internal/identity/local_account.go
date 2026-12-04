package identity

import (
	"context"
	"fmt"
	"strings"
)

// CreateLocalAccount creates a password account whose email the self-host
// operator explicitly attests. Use the hosted pending-registration flow instead.
func (s *Store) CreateLocalAccount(ctx context.Context, email, password string) (User, error) {
	email = strings.TrimSpace(email)
	key, err := emailKey(email)
	if err != nil {
		return User{}, err
	}
	if err := validatePassword(password); err != nil {
		return User{}, err
	}
	phc, err := hashPassword(password)
	if err != nil {
		return User{}, fmt.Errorf("hash local account password: %w", err)
	}
	id, err := randomID("user_")
	if err != nil {
		return User{}, fmt.Errorf("generate local account ID: %w", err)
	}
	now := timestamp()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, fmt.Errorf("begin local account transaction: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO users(id,email,email_key,email_verified_at,created_at,updated_at) VALUES (?,?,?,?,?,?)`, id, email, key, now, now, now); err != nil {
		return User{}, fmt.Errorf("create local account: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO password_credentials(user_id,phc_hash,updated_at) VALUES (?,?,?)`, id, phc, now); err != nil {
		return User{}, fmt.Errorf("store local account password: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return User{}, fmt.Errorf("commit local account: %w", err)
	}
	return User{ID: id, Email: email}, nil
}
