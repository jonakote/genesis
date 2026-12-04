package identity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

const (
	DemoAccountEmail     = "preview@genesis.invalid"
	DemoOrganizationName = "Genesis Studio"
)

// EnsureDemoWorkspace creates a disposable preview identity in an empty
// identity database and returns it on later starts. It refuses databases that
// contain any non-demo account so demo mode cannot expose existing accounts.
func (s *Store) EnsureDemoWorkspace(ctx context.Context) (User, error) {
	if err := ctx.Err(); err != nil {
		return User{}, err
	}
	var userCount int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&userCount); err != nil {
		return User{}, fmt.Errorf("count demo database accounts: %w", err)
	}
	var user User
	switch userCount {
	case 0:
		password, err := newOpaqueToken(32)
		if err != nil {
			return User{}, fmt.Errorf("generate demo-only credential: %w", err)
		}
		user, err = s.CreateLocalAccount(ctx, DemoAccountEmail, password)
		if err != nil {
			return User{}, fmt.Errorf("create demo account: %w", err)
		}
	case 1:
		var verified, disabled sql.NullString
		err := s.db.QueryRowContext(ctx, `SELECT id,email,email_verified_at,disabled_at FROM users WHERE email_key=?`, DemoAccountEmail).Scan(&user.ID, &user.Email, &verified, &disabled)
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, errors.New("demo mode requires an empty database or its reserved preview account; use a dedicated data volume")
		}
		if err != nil {
			return User{}, fmt.Errorf("load demo account: %w", err)
		}
		if !verified.Valid || disabled.Valid {
			return User{}, errors.New("reserved preview account is unverified or disabled; refusing demo mode")
		}
	default:
		return User{}, errors.New("demo mode requires an empty database or a single reserved preview account; use a dedicated data volume")
	}

	orgs, err := s.ListOrganizations(ctx, user.ID)
	if err != nil {
		return User{}, fmt.Errorf("list demo organizations: %w", err)
	}
	if len(orgs) == 0 {
		if _, err := s.CreateOrganization(ctx, user.ID, DemoOrganizationName); err != nil {
			return User{}, fmt.Errorf("create demo organization: %w", err)
		}
	}
	return user, nil
}
