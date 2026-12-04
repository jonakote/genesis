package identity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jonakote/genesis/genesis-engine/internal/store"
)

var ErrBootstrapComplete = errors.New("deployment bootstrap is already complete")

// Bootstrap creates the initial verified owner and organization exactly once.
// If filesystem provisioning is interrupted, the same credentials can resume
// the pending bootstrap without creating another principal or organization.
func (s *Store) Bootstrap(ctx context.Context, email, password, orgName string) (User, Organization, error) {
	email = strings.TrimSpace(email)
	emailKeyValue, err := emailKey(email)
	if err != nil {
		return User{}, Organization{}, err
	}
	if err := validatePassword(password); err != nil {
		return User{}, Organization{}, err
	}
	orgName = strings.TrimSpace(orgName)
	if orgName == "" || !utf8.ValidString(orgName) || utf8.RuneCountInString(orgName) > 128 {
		return User{}, Organization{}, errors.New("organization name must contain 1 to 128 valid Unicode characters")
	}
	phc, err := hashPassword(password)
	if err != nil {
		return User{}, Organization{}, fmt.Errorf("hash bootstrap password: %w", err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, Organization{}, fmt.Errorf("begin bootstrap transaction: %w", err)
	}
	defer tx.Rollback()
	var userID, orgID string
	var completed sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT owner_user_id, org_id, completed_at FROM deployment_bootstrap WHERE singleton_id=1`).Scan(&userID, &orgID, &completed)
	if errors.Is(err, sql.ErrNoRows) {
		var users int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&users); err != nil {
			return User{}, Organization{}, fmt.Errorf("check first account: %w", err)
		}
		if users != 0 {
			return User{}, Organization{}, ErrBootstrapComplete
		}
		userID, err = randomID("user_")
		if err != nil {
			return User{}, Organization{}, err
		}
		orgID, err = randomID("org_")
		if err != nil {
			return User{}, Organization{}, err
		}
		now := formatTime(time.Now().UTC())
		if _, err := tx.ExecContext(ctx, `INSERT INTO users(id,email,email_key,email_verified_at,created_at,updated_at) VALUES (?,?,?,?,?,?)`, userID, email, emailKeyValue, now, now, now); err != nil {
			return User{}, Organization{}, fmt.Errorf("create bootstrap owner: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO password_credentials(user_id,phc_hash,updated_at) VALUES (?,?,?)`, userID, phc, now); err != nil {
			return User{}, Organization{}, fmt.Errorf("store bootstrap credential: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO org_registry(id,name,data_dir_key,status,created_at,updated_at) VALUES (?,?,?,'creating',?,?)`, orgID, orgName, orgID, now, now); err != nil {
			return User{}, Organization{}, fmt.Errorf("register bootstrap organization: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO org_memberships(org_id,user_id,role,status,created_at) VALUES (?,?,'owner','active',?)`, orgID, userID, now); err != nil {
			return User{}, Organization{}, fmt.Errorf("grant bootstrap owner membership: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO deployment_bootstrap(singleton_id,owner_user_id,org_id,completed_at) VALUES (1,?,?,NULL)`, userID, orgID); err != nil {
			return User{}, Organization{}, fmt.Errorf("record bootstrap state: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return User{}, Organization{}, fmt.Errorf("commit bootstrap identity records: %w", err)
		}
	} else {
		if err != nil {
			return User{}, Organization{}, fmt.Errorf("read bootstrap state: %w", err)
		}
		if completed.Valid {
			return User{}, Organization{}, ErrBootstrapComplete
		}
		var storedEmail, storedPHC, storedOrgName, status string
		var verified, disabled sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT email, email_verified_at, disabled_at, (SELECT phc_hash FROM password_credentials WHERE user_id=users.id) FROM users WHERE id=?`, userID).Scan(&storedEmail, &verified, &disabled, &storedPHC); err != nil {
			return User{}, Organization{}, fmt.Errorf("read pending bootstrap owner: %w", err)
		}
		storedKey, keyErr := emailKey(storedEmail)
		if keyErr != nil || storedKey != emailKeyValue || !verified.Valid || disabled.Valid || !verifyPHC(storedPHC, password) {
			return User{}, Organization{}, ErrInvalidCredentials
		}
		var membershipRole string
		if err := tx.QueryRowContext(ctx, `SELECT role FROM org_memberships WHERE org_id=? AND user_id=? AND status='active'`, orgID, userID).Scan(&membershipRole); err != nil || membershipRole != "owner" {
			return User{}, Organization{}, ErrBootstrapComplete
		}
		if err := tx.QueryRowContext(ctx, `SELECT name,status FROM org_registry WHERE id=?`, orgID).Scan(&storedOrgName, &status); err != nil {
			return User{}, Organization{}, fmt.Errorf("read pending bootstrap organization: %w", err)
		}
		if storedOrgName != orgName || (status != "creating" && status != "error" && status != "active") {
			return User{}, Organization{}, ErrBootstrapComplete
		}
		if status == "active" {
			if _, err := tx.ExecContext(ctx, `UPDATE deployment_bootstrap SET completed_at=? WHERE singleton_id=1 AND completed_at IS NULL`, formatTime(time.Now().UTC())); err != nil {
				return User{}, Organization{}, fmt.Errorf("finish bootstrap marker: %w", err)
			}
			if err := tx.Commit(); err != nil {
				return User{}, Organization{}, fmt.Errorf("commit recovered bootstrap state: %w", err)
			}
			return User{ID: userID, Email: storedEmail}, Organization{ID: orgID, Name: storedOrgName, Status: "active", Role: "owner"}, nil
		}
		if err := tx.Commit(); err != nil {
			return User{}, Organization{}, fmt.Errorf("commit bootstrap recovery state: %w", err)
		}
	}

	user := User{ID: userID, Email: email}
	var name string
	if err := s.db.QueryRowContext(ctx, `SELECT name FROM org_registry WHERE id=?`, orgID).Scan(&name); err != nil {
		return user, Organization{ID: orgID}, fmt.Errorf("read bootstrap organization: %w", err)
	}
	org := Organization{ID: orgID, Name: name, Status: "creating", Role: "owner"}
	orgStore, err := store.OpenOrg(ctx, s.home, orgID)
	if err != nil {
		_, markErr := s.db.ExecContext(ctx, `UPDATE org_registry SET status='error',updated_at=? WHERE id=? AND status IN ('creating','error')`, formatTime(time.Now().UTC()), orgID)
		if markErr != nil {
			return user, org, fmt.Errorf("provision bootstrap organization: %v; mark recovery state: %w", err, markErr)
		}
		return user, org, fmt.Errorf("provision bootstrap organization: %w", err)
	}
	if err := orgStore.Close(); err != nil {
		return user, org, fmt.Errorf("close bootstrap organization store: %w", err)
	}
	now := formatTime(time.Now().UTC())
	finish, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return user, org, fmt.Errorf("begin bootstrap completion: %w", err)
	}
	defer finish.Rollback()
	if _, err := finish.ExecContext(ctx, `UPDATE org_registry SET status='active',updated_at=? WHERE id=? AND status IN ('creating','error','active')`, now, orgID); err != nil {
		return user, org, fmt.Errorf("activate bootstrap organization: %w", err)
	}
	if _, err := finish.ExecContext(ctx, `UPDATE deployment_bootstrap SET completed_at=? WHERE singleton_id=1 AND completed_at IS NULL`, now); err != nil {
		return user, org, fmt.Errorf("complete bootstrap marker: %w", err)
	}
	if err := finish.Commit(); err != nil {
		return user, org, fmt.Errorf("commit bootstrap completion: %w", err)
	}
	org.Status = "active"
	return user, org, nil
}
