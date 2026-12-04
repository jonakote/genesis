package identity

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenCreatesPrivateMigratedIdentityDatabase(t *testing.T) {
	home := t.TempDir()
	if err := os.Chmod(home, 0o755); err != nil {
		t.Fatalf("make home fixture permissive: %v", err)
	}
	store, err := Open(context.Background(), home)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()

	homeInfo, err := os.Stat(home)
	if err != nil {
		t.Fatalf("stat deployment home: %v", err)
	}
	if got := homeInfo.Mode().Perm(); got != 0o700 {
		t.Fatalf("deployment home mode = %04o, want 0700", got)
	}
	info, err := os.Stat(filepath.Join(home, "identity.db"))
	if err != nil {
		t.Fatalf("identity.db was not created: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("identity.db mode = %04o, want 0600", got)
	}
	var migrations int
	if err := store.DB().QueryRowContext(context.Background(), `SELECT count(*) FROM schema_migrations`).Scan(&migrations); err != nil {
		t.Fatalf("read migration ledger: %v", err)
	}
	if migrations != 3 {
		t.Fatalf("migration count = %d, want 3", migrations)
	}
}
