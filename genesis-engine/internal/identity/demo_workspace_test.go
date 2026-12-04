package identity

import (
	"context"
	"testing"
)

func TestEnsureDemoWorkspaceCreatesOneStableLocalIdentity(t *testing.T) {
	store, err := Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()

	first, err := store.EnsureDemoWorkspace(context.Background())
	if err != nil {
		t.Fatalf("first EnsureDemoWorkspace() error = %v", err)
	}
	if first.Email != "preview@genesis.invalid" {
		t.Fatalf("demo email = %q; want preview@genesis.invalid", first.Email)
	}
	orgs, err := store.ListOrganizations(context.Background(), first.ID)
	if err != nil || len(orgs) != 1 || orgs[0].Name != "Genesis Studio" {
		t.Fatalf("demo organizations = %#v, err=%v; want one Genesis Studio organization", orgs, err)
	}

	second, err := store.EnsureDemoWorkspace(context.Background())
	if err != nil {
		t.Fatalf("second EnsureDemoWorkspace() error = %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("demo identity changed across starts: %q then %q", first.ID, second.ID)
	}
	orgs, err = store.ListOrganizations(context.Background(), second.ID)
	if err != nil || len(orgs) != 1 {
		t.Fatalf("second demo organization count = %d, err=%v; want 1", len(orgs), err)
	}
}

func TestEnsureDemoWorkspaceRefusesDatabaseWithOtherAccounts(t *testing.T) {
	store, err := Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()
	if _, err := store.CreateLocalAccount(context.Background(), "owner@example.test", "a sufficiently long test password"); err != nil {
		t.Fatalf("CreateLocalAccount() error = %v", err)
	}
	if _, err := store.EnsureDemoWorkspace(context.Background()); err == nil {
		t.Fatal("EnsureDemoWorkspace() succeeded on a database with an unrelated account")
	}
}
