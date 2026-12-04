package identity

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
	"time"
)

func TestInvitationIsHashedSingleUseAndGrantsOnlyMemberAccess(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()
	owner, err := store.CreateUser(ctx, "owner@example.test")
	if err != nil {
		t.Fatalf("create owner: %v", err)
	}
	if err := store.VerifyEmail(ctx, owner.ID); err != nil {
		t.Fatalf("verify owner: %v", err)
	}
	org, err := store.CreateOrganization(ctx, owner.ID, "Team")
	if err != nil {
		t.Fatalf("create organization: %v", err)
	}
	member, err := store.CreateUser(ctx, "member@example.test")
	if err != nil {
		t.Fatalf("create member: %v", err)
	}
	if err := store.VerifyEmail(ctx, member.ID); err != nil {
		t.Fatalf("verify member: %v", err)
	}
	if err := store.Authorize(ctx, member.ID, org.ID, "member"); !errors.Is(err, ErrNotAuthorized) {
		t.Fatalf("uninvited access error = %v, want ErrNotAuthorized", err)
	}
	invitation, token, err := store.CreateInvitation(ctx, owner.ID, org.ID, member.Email, "member", 24*time.Hour)
	if err != nil {
		t.Fatalf("CreateInvitation() error = %v", err)
	}
	if invitation.Role != "member" || token == "" {
		t.Fatalf("invitation = %#v token empty=%t", invitation, token == "")
	}
	tokenHash := sha256.Sum256([]byte(token))
	var stored []byte
	if err := store.db.QueryRowContext(ctx, `SELECT token_hash FROM invitations WHERE id = ?`, invitation.ID).Scan(&stored); err != nil {
		t.Fatalf("read invitation token hash: %v", err)
	}
	if string(stored) != string(tokenHash[:]) {
		t.Fatal("invitation token is not stored as its SHA-256 hash")
	}
	if err := store.AcceptInvitation(ctx, member.ID, token); err != nil {
		t.Fatalf("AcceptInvitation() error = %v", err)
	}
	if err := store.Authorize(ctx, member.ID, org.ID, "member"); err != nil {
		t.Fatalf("authorized member was denied: %v", err)
	}
	if err := store.Authorize(ctx, member.ID, org.ID, "admin"); !errors.Is(err, ErrNotAuthorized) {
		t.Fatalf("member admin access error = %v, want ErrNotAuthorized", err)
	}
	if err := store.AcceptInvitation(ctx, member.ID, token); !errors.Is(err, ErrInvalidInvitation) {
		t.Fatalf("replayed invitation error = %v, want ErrInvalidInvitation", err)
	}
}
