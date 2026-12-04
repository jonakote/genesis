package identity

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestBootstrapRecoversInterruptedInitialOrganizationProvisioning(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "orgs"), []byte("blocks directory creation"), 0o600); err != nil { t.Fatalf("create blocker: %v", err) }
	store, err := Open(ctx, home)
	if err != nil { t.Fatalf("Open() error = %v", err) }
	defer store.Close()
	user, org, err := store.Bootstrap(ctx, "owner@example.test", "a bootstrap password with length", "Initial")
	if err == nil { t.Fatal("Bootstrap() unexpectedly succeeded while org directory creation was blocked") }
	if user.ID == "" || org.ID == "" { t.Fatalf("failed bootstrap lost recovery identifiers: user=%#v org=%#v", user, org) }
	if err := os.Remove(filepath.Join(home, "orgs")); err != nil { t.Fatalf("remove blocker: %v", err) }
	user2, org2, err := store.Bootstrap(ctx, "owner@example.test", "a bootstrap password with length", "Initial")
	if err != nil { t.Fatalf("Bootstrap() recovery error = %v", err) }
	if user2.ID != user.ID || org2.ID != org.ID || org2.Status != "active" { t.Fatalf("recovered bootstrap = %#v %#v, want original active account/org", user2, org2) }
	if _, _, err := store.Bootstrap(ctx, "owner@example.test", "a bootstrap password with length", "Initial"); !errors.Is(err, ErrBootstrapComplete) { t.Fatalf("second completed bootstrap error = %v, want ErrBootstrapComplete", err) }
}
