package identity

import (
	"context"
	"testing"
)

func TestCreateLocalAccountCreatesVerifiedPasswordAccountAtomically(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()
	user, err := store.CreateLocalAccount(ctx, "Local@Example.test", "a local account password")
	if err != nil {
		t.Fatalf("CreateLocalAccount() error = %v", err)
	}
	if authenticated, err := store.AuthenticatePassword(ctx, "local@example.test", "a local account password"); err != nil || authenticated.ID != user.ID {
		t.Fatalf("AuthenticatePassword() = %#v, %v", authenticated, err)
	}
	if _, err := store.CreateLocalAccount(ctx, "LOCAL@example.test", "a local account password"); err == nil {
		t.Fatal("CreateLocalAccount() allowed duplicate case-insensitive email")
	}
	var verified string
	if err := store.db.QueryRowContext(ctx, `SELECT email_verified_at FROM users WHERE id=?`, user.ID).Scan(&verified); err != nil || verified == "" {
		t.Fatalf("local account verified timestamp = %q, err=%v", verified, err)
	}
}
