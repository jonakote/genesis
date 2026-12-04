package identity

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jonakote/genesis/genesis-engine/internal/store"
)

var (
	ErrNotAuthorized     = errors.New("not authorized for organization")
	ErrInvalidInvitation = errors.New("invalid or expired invitation")
)

const (
	DefaultInvitationLifetime = 7 * 24 * time.Hour
	maxInvitationLifetime     = 30 * 24 * time.Hour
)

type Invitation struct {
	ID        string
	OrgID     string
	Email     string
	Role      string
	ExpiresAt time.Time
}

func (s *Store) CreateInvitation(ctx context.Context, actorID, orgID, email, role string, lifetime time.Duration) (Invitation, string, error) {
	if role != "admin" && role != "member" {
		return Invitation{}, "", errors.New("invitation role must be admin or member")
	}
	if lifetime <= 0 {
		lifetime = DefaultInvitationLifetime
	}
	if lifetime > maxInvitationLifetime {
		return Invitation{}, "", errors.New("invitation lifetime exceeds 30 days")
	}
	key, err := emailKey(strings.TrimSpace(email))
	if err != nil {
		return Invitation{}, "", err
	}
	if err := s.Authorize(ctx, actorID, orgID, "admin"); err != nil {
		return Invitation{}, "", err
	}
	var active int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM org_memberships m JOIN users u ON u.id=m.user_id WHERE m.org_id=? AND m.status='active' AND u.email_key=?`, orgID, key).Scan(&active); err != nil {
		return Invitation{}, "", fmt.Errorf("check existing organization membership: %w", err)
	}
	if active != 0 {
		return Invitation{}, "", errors.New("email already has active organization membership")
	}
	token, err := newOpaqueToken(32)
	if err != nil {
		return Invitation{}, "", err
	}
	id, err := randomID("invite_")
	if err != nil {
		return Invitation{}, "", err
	}
	now := time.Now().UTC()
	expires := now.Add(lifetime)
	tokenHash := sha256.Sum256([]byte(token))
	_, err = s.db.ExecContext(ctx, `INSERT INTO invitations(id, org_id, email_key, role, token_hash, inviter_user_id, expires_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, id, orgID, key, role, tokenHash[:], actorID, formatTime(expires), formatTime(now))
	if err != nil {
		return Invitation{}, "", fmt.Errorf("create invitation: %w", err)
	}
	return Invitation{ID: id, OrgID: orgID, Email: strings.TrimSpace(email), Role: role, ExpiresAt: expires}, token, nil
}

func (s *Store) AcceptInvitation(ctx context.Context, userID, token string) error {
	if len(token) != 43 {
		return ErrInvalidInvitation
	}
	tokenHash := sha256.Sum256([]byte(token))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin invitation acceptance: %w", err)
	}
	var emailKeyValue, verified, disabled sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT email_key, email_verified_at, disabled_at FROM users WHERE id=?`, userID).Scan(&emailKeyValue, &verified, &disabled); err != nil {
		_ = tx.Rollback()
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInvalidInvitation
		}
		return fmt.Errorf("load invitation recipient: %w", err)
	}
	if !emailKeyValue.Valid || !verified.Valid || disabled.Valid {
		_ = tx.Rollback()
		return ErrInvalidInvitation
	}
	var inviteID, orgID, invitedEmail, role, expiresText string
	err = tx.QueryRowContext(ctx, `SELECT id, org_id, email_key, role, expires_at FROM invitations WHERE token_hash=? AND accepted_at IS NULL AND revoked_at IS NULL`, tokenHash[:]).Scan(&inviteID, &orgID, &invitedEmail, &role, &expiresText)
	if errors.Is(err, sql.ErrNoRows) {
		_ = tx.Rollback()
		return ErrInvalidInvitation
	}
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("read invitation: %w", err)
	}
	expires, err := time.Parse(time.RFC3339Nano, expiresText)
	if err != nil || !time.Now().UTC().Before(expires) || invitedEmail != emailKeyValue.String || (role != "admin" && role != "member") {
		_ = tx.Rollback()
		return ErrInvalidInvitation
	}
	var orgStatus string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM org_registry WHERE id=?`, orgID).Scan(&orgStatus); err != nil || orgStatus != "active" {
		_ = tx.Rollback()
		return ErrInvalidInvitation
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO org_memberships(org_id, user_id, role, status, created_at) VALUES (?, ?, ?, 'active', ?)`, orgID, userID, role, formatTime(time.Now().UTC())); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("grant invited membership: %w", err)
	}
	result, err := tx.ExecContext(ctx, `UPDATE invitations SET accepted_by=?, accepted_at=? WHERE id=? AND accepted_at IS NULL AND revoked_at IS NULL`, userID, formatTime(time.Now().UTC()), inviteID)
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("consume invitation: %w", err)
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		_ = tx.Rollback()
		if err != nil {
			return fmt.Errorf("consume invitation result: %w", err)
		}
		return ErrInvalidInvitation
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit invitation acceptance: %w", err)
	}
	return nil
}

func (s *Store) Authorize(ctx context.Context, userID, orgID, requiredRole string) error {
	needed := roleRank(requiredRole)
	if needed == 0 {
		return errors.New("unknown required organization role")
	}
	var role string
	err := s.db.QueryRowContext(ctx, `SELECT m.role FROM org_memberships m JOIN org_registry o ON o.id=m.org_id JOIN users u ON u.id=m.user_id WHERE m.user_id=? AND m.org_id=? AND m.status='active' AND o.status='active' AND u.disabled_at IS NULL`, userID, orgID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotAuthorized
	}
	if err != nil {
		return fmt.Errorf("authorize organization request: %w", err)
	}
	if roleRank(role) < needed {
		return ErrNotAuthorized
	}
	return nil
}

func (s *Store) OpenAuthorizedOrg(ctx context.Context, userID, orgID, requiredRole string) (*store.OrgStore, error) {
	if err := s.Authorize(ctx, userID, orgID, requiredRole); err != nil {
		return nil, err
	}
	var dataDirKey string
	if err := s.db.QueryRowContext(ctx, `SELECT data_dir_key FROM org_registry WHERE id=? AND status='active'`, orgID).Scan(&dataDirKey); errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotAuthorized
	} else if err != nil {
		return nil, fmt.Errorf("resolve authorized organization store: %w", err)
	}
	orgStore, err := store.OpenOrg(ctx, s.home, dataDirKey)
	if err != nil {
		return nil, fmt.Errorf("open authorized organization store: %w", err)
	}
	return orgStore, nil
}

func roleRank(role string) int {
	switch role {
	case "member":
		return 1
	case "admin":
		return 2
	case "owner":
		return 3
	default:
		return 0
	}
}
