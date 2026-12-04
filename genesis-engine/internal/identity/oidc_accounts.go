package identity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// FindOIDCUser resolves only the exact verified (issuer, subject) pair.
func (s *Store) FindOIDCUser(ctx context.Context, issuer, subject string) (User, error) {
	if err := validateExternalOIDCIdentity(issuer, subject); err != nil {
		return User{}, ErrNotFound
	}
	var user User
	var verified, disabled sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT u.id, u.email, u.email_verified_at, u.disabled_at FROM external_identities x JOIN users u ON u.id=x.user_id WHERE x.issuer=? AND x.subject=?`, issuer, subject).Scan(&user.ID, &user.Email, &verified, &disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("find OIDC identity: %w", err)
	}
	if !verified.Valid || disabled.Valid {
		return User{}, ErrInvalidCredentials
	}
	return user, nil
}

// CreateOIDCUser creates a verified account and external identity atomically;
// it never associates an existing account by email.
func (s *Store) CreateOIDCUser(ctx context.Context, issuer, subject, email string, emailVerified bool) (User, error) {
	if !emailVerified {
		return User{}, ErrEmailUnverified
	}
	if validateExternalOIDCIdentity(issuer, subject) != nil {
		return User{}, ErrInvalidOIDCResponse
	}
	email = strings.TrimSpace(email)
	key, err := emailKey(email)
	if err != nil {
		return User{}, err
	}
	userID, err := randomID("user_")
	if err != nil {
		return User{}, fmt.Errorf("generate OIDC account ID: %w", err)
	}
	externalID, err := randomID("ext_")
	if err != nil {
		return User{}, fmt.Errorf("generate external identity ID: %w", err)
	}
	now := timestamp()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, fmt.Errorf("begin OIDC account transaction: %w", err)
	}
	defer tx.Rollback()
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE email_key=?`, key).Scan(&count); err != nil {
		return User{}, fmt.Errorf("check OIDC account email: %w", err)
	}
	if count != 0 {
		return User{}, ErrOIDCEmailInUse
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM external_identities WHERE issuer=? AND subject=?`, issuer, subject).Scan(&count); err != nil {
		return User{}, fmt.Errorf("check OIDC subject: %w", err)
	}
	if count != 0 {
		return User{}, ErrOIDCIdentityInUse
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO users(id,email,email_key,email_verified_at,created_at,updated_at) VALUES (?,?,?,?,?,?)`, userID, email, key, now, now, now); err != nil {
		return User{}, fmt.Errorf("create OIDC account: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO external_identities(id,user_id,issuer,subject,linked_at) VALUES (?,?,?,?,?)`, externalID, userID, issuer, subject, now); err != nil {
		return User{}, fmt.Errorf("link OIDC subject to new account: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return User{}, fmt.Errorf("commit OIDC account: %w", err)
	}
	return User{ID: userID, Email: email}, nil
}

// LinkOIDCIdentity is called only after an authenticated user explicitly starts
// linking. Email claims are deliberately not part of this operation.
func (s *Store) LinkOIDCIdentity(ctx context.Context, userID, issuer, subject string) error {
	if userID == "" || validateExternalOIDCIdentity(issuer, subject) != nil {
		return ErrInvalidOIDCResponse
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin OIDC link transaction: %w", err)
	}
	defer tx.Rollback()
	var linkedUserID string
	err = tx.QueryRowContext(ctx, `SELECT user_id FROM external_identities WHERE issuer=? AND subject=?`, issuer, subject).Scan(&linkedUserID)
	if err == nil {
		if linkedUserID == userID {
			return tx.Commit()
		}
		return ErrOIDCIdentityInUse
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("check OIDC identity link: %w", err)
	}
	var verified, disabled sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT email_verified_at, disabled_at FROM users WHERE id=?`, userID).Scan(&verified, &disabled); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("check OIDC link account: %w", err)
	}
	if !verified.Valid {
		return ErrEmailUnverified
	}
	if disabled.Valid {
		return ErrInvalidCredentials
	}
	externalID, err := randomID("ext_")
	if err != nil {
		return fmt.Errorf("generate OIDC identity ID: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO external_identities(id,user_id,issuer,subject,linked_at) VALUES (?,?,?,?,?)`, externalID, userID, issuer, subject, timestamp()); err != nil {
		return fmt.Errorf("save OIDC identity link: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit OIDC link: %w", err)
	}
	return nil
}

func validateExternalOIDCIdentity(issuer, subject string) error {
	if _, err := parseHTTPSURL(issuer); err != nil {
		return err
	}
	if len(subject) == 0 || len(subject) > 255 {
		return errors.New("invalid OIDC subject")
	}
	for _, r := range subject {
		if r < 0x21 || r > 0x7e {
			return errors.New("invalid OIDC subject")
		}
	}
	return nil
}
