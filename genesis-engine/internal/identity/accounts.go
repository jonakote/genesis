package identity

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jonakote/genesis/genesis-engine/internal/store"
)

var (
	ErrNotFound        = errors.New("identity record not found")
	ErrEmailUnverified = errors.New("verified email required")
)

// User is the deployment-wide account principal.
type User struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

// Organization is the deployment registry entry for a tenant store.
type Organization struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	Role      string    `json:"role,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// Membership grants one user a role in one organization.
type Membership struct {
	UserID string `json:"user_id"`
	OrgID  string `json:"org_id"`
	Role   string `json:"role"`
	Status string `json:"status"`
}

// CreateUser creates an unverified account record. Public registration should
// create accounts only after consuming a verification token; bootstrap may
// explicitly verify the address through VerifyEmail.
func (s *Store) CreateUser(ctx context.Context, email string) (User, error) {
	email = strings.TrimSpace(email)
	key, err := emailKey(email)
	if err != nil {
		return User{}, err
	}
	id, err := randomID("user_")
	if err != nil {
		return User{}, fmt.Errorf("generate user ID: %w", err)
	}
	now := timestamp()
	_, err = s.db.ExecContext(ctx, `INSERT INTO users(id, email, email_key, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`, id, email, key, now, now)
	if err != nil {
		return User{}, fmt.Errorf("create user: %w", err)
	}
	return User{ID: id, Email: email}, nil
}

// VerifyEmail marks the account email verified. In production this is called
// only after a matching, unexpired, one-use verification token is consumed.
func (s *Store) VerifyEmail(ctx context.Context, userID string) error {
	result, err := s.db.ExecContext(ctx, `UPDATE users SET email_verified_at = ?, updated_at = ? WHERE id = ? AND disabled_at IS NULL`, timestamp(), timestamp(), userID)
	if err != nil {
		return fmt.Errorf("verify user email: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("verify user email result: %w", err)
	}
	if n != 1 {
		return ErrNotFound
	}
	return nil
}

// CreateOrganization provisions a tenant store and makes the creator its first
// active owner. A failed filesystem step leaves an error registry entry that
// cannot be opened as an active tenant.
func (s *Store) CreateOrganization(ctx context.Context, userID, name string) (Organization, error) {
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 128 {
		return Organization{}, errors.New("organization name must contain 1 to 128 valid Unicode characters")
	}
	var verified sql.NullString
	var disabled sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT email_verified_at, disabled_at FROM users WHERE id = ?`, userID).Scan(&verified, &disabled); errors.Is(err, sql.ErrNoRows) {
		return Organization{}, ErrNotFound
	} else if err != nil {
		return Organization{}, fmt.Errorf("check organization creator: %w", err)
	}
	if disabled.Valid {
		return Organization{}, errors.New("disabled account cannot create an organization")
	}
	if !verified.Valid {
		return Organization{}, ErrEmailUnverified
	}
	orgID, err := randomID("org_")
	if err != nil {
		return Organization{}, fmt.Errorf("generate organization ID: %w", err)
	}
	now := timestamp()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Organization{}, fmt.Errorf("begin organization registry transaction: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO org_registry(id, name, data_dir_key, status, created_at, updated_at) VALUES (?, ?, ?, 'creating', ?, ?)`, orgID, name, orgID, now, now); err != nil {
		_ = tx.Rollback()
		return Organization{}, fmt.Errorf("register organization: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO org_memberships(org_id, user_id, role, status, created_at) VALUES (?, ?, 'owner', 'active', ?)`, orgID, userID, now); err != nil {
		_ = tx.Rollback()
		return Organization{}, fmt.Errorf("create initial owner membership: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Organization{}, fmt.Errorf("commit organization registry: %w", err)
	}
	orgStore, err := store.OpenOrg(ctx, s.home, orgID)
	if err != nil {
		_, updateErr := s.db.ExecContext(ctx, `UPDATE org_registry SET status = 'error', updated_at = ? WHERE id = ? AND status = 'creating'`, timestamp(), orgID)
		if updateErr != nil {
			return Organization{}, fmt.Errorf("initialize organization store: %v; mark registry error: %w", err, updateErr)
		}
		return Organization{}, fmt.Errorf("initialize organization store: %w", err)
	}
	if err := orgStore.Close(); err != nil {
		return Organization{}, fmt.Errorf("close initialized organization store: %w", err)
	}
	result, err := s.db.ExecContext(ctx, `UPDATE org_registry SET status = 'active', updated_at = ? WHERE id = ? AND status = 'creating'`, timestamp(), orgID)
	if err != nil {
		return Organization{}, fmt.Errorf("activate organization registry entry: %w", err)
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		if err != nil {
			return Organization{}, fmt.Errorf("activate organization result: %w", err)
		}
		return Organization{}, errors.New("organization registry state changed during provisioning")
	}
	created, _ := time.Parse(time.RFC3339Nano, now)
	return Organization{ID: orgID, Name: name, Status: "active", Role: "owner", CreatedAt: created}, nil
}

// Membership returns the membership for one organization/user pair.
func (s *Store) Membership(ctx context.Context, userID, orgID string) (Membership, error) {
	var membership Membership
	err := s.db.QueryRowContext(ctx, `SELECT user_id, org_id, role, status FROM org_memberships WHERE user_id = ? AND org_id = ?`, userID, orgID).Scan(&membership.UserID, &membership.OrgID, &membership.Role, &membership.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return Membership{}, ErrNotFound
	}
	if err != nil {
		return Membership{}, fmt.Errorf("read organization membership: %w", err)
	}
	return membership, nil
}

// ListOrganizations returns only active organizations with active memberships.
func (s *Store) ListOrganizations(ctx context.Context, userID string) ([]Organization, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT o.id, o.name, o.status, m.role, o.created_at FROM org_registry o JOIN org_memberships m ON m.org_id = o.id WHERE m.user_id = ? AND m.status = 'active' AND o.status = 'active' ORDER BY o.name, o.id`, userID)
	if err != nil {
		return nil, fmt.Errorf("list organizations: %w", err)
	}
	defer rows.Close()
	var orgs []Organization
	for rows.Next() {
		var org Organization
		var created string
		if err := rows.Scan(&org.ID, &org.Name, &org.Status, &org.Role, &created); err != nil {
			return nil, fmt.Errorf("scan organization: %w", err)
		}
		org.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
		if err != nil {
			return nil, fmt.Errorf("parse organization creation time: %w", err)
		}
		orgs = append(orgs, org)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate organizations: %w", err)
	}
	return orgs, nil
}

func emailKey(email string) (string, error) {
	if email == "" || strings.ContainsAny(email, "\r\n\x00") {
		return "", errors.New("valid email address required")
	}
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || !strings.Contains(parsed.Address, "@") {
		return "", errors.New("valid email address required")
	}
	return strings.ToLower(email), nil
}

func randomID(prefix string) (string, error) {
	var data [16]byte
	if _, err := rand.Read(data[:]); err != nil {
		return "", err
	}
	data[6] = (data[6] & 0x0f) | 0x40
	data[8] = (data[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(data[:])
	return prefix + encoded[:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:], nil
}

func timestamp() string { return time.Now().UTC().Format(time.RFC3339Nano) }
