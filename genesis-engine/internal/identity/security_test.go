package identity

import (
	"context"
	"strings"
	"testing"
)

func TestIdentityMigrationLedgerRejectsGaps(t *testing.T) {
	home := t.TempDir()
	store, err := Open(context.Background(), home)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	var latest int
	if err := store.db.QueryRow(`SELECT max(version) FROM schema_migrations`).Scan(&latest); err != nil {
		t.Fatalf("read latest migration version: %v", err)
	}
	if _, err := store.db.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES (?, 'fixture')`, latest+2); err != nil {
		t.Fatalf("insert migration gap fixture: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if reopened, err := Open(context.Background(), home); err == nil {
		_ = reopened.Close()
		t.Fatal("Open() accepted a gapped migration ledger")
	} else if !strings.Contains(err.Error(), "sequence gap") {
		t.Fatalf("Open() error = %v, want migration sequence gap", err)
	}
}

func TestDatabaseCannotRemoveLastActiveOwner(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()
	user, err := store.CreateUser(ctx, "owner@example.test")
	if err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}
	if err := store.VerifyEmail(ctx, user.ID); err != nil {
		t.Fatalf("VerifyEmail() error = %v", err)
	}
	org, err := store.CreateOrganization(ctx, user.ID, "Only owner")
	if err != nil {
		t.Fatalf("CreateOrganization() error = %v", err)
	}
	if _, err := store.db.Exec(`DELETE FROM org_memberships WHERE org_id=? AND user_id=?`, org.ID, user.ID); err == nil {
		t.Fatal("deleted the organization's last active owner")
	}
	if err := store.Authorize(ctx, user.ID, org.ID, "owner"); err != nil {
		t.Fatalf("owner authorization after rejected delete: %v", err)
	}
}
