package identity

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestCreateVerifiedUserCreatesOrgWithOwnerMembership(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	store, err := Open(ctx, home)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()

	user, err := store.CreateUser(ctx, "Owner@Example.test")
	if err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}
	if err := store.VerifyEmail(ctx, user.ID); err != nil {
		t.Fatalf("VerifyEmail() error = %v", err)
	}
	org, err := store.CreateOrganization(ctx, user.ID, "Research Team")
	if err != nil {
		t.Fatalf("CreateOrganization() error = %v", err)
	}
	if org.Status != "active" {
		t.Fatalf("organization status = %q, want active", org.Status)
	}

	membership, err := store.Membership(ctx, user.ID, org.ID)
	if err != nil {
		t.Fatalf("Membership() error = %v", err)
	}
	if membership.Role != "owner" || membership.Status != "active" {
		t.Fatalf("membership = %#v, want active owner", membership)
	}
	if _, err := os.Stat(filepath.Join(home, "orgs", org.ID, "state.db")); err != nil {
		t.Fatalf("organization store was not initialized: %v", err)
	}
	orgs, err := store.ListOrganizations(ctx, user.ID)
	if err != nil {
		t.Fatalf("ListOrganizations() error = %v", err)
	}
	if len(orgs) != 1 || orgs[0].ID != org.ID {
		t.Fatalf("ListOrganizations() = %#v, want only %q", orgs, org.ID)
	}
}
