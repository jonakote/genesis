package identity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"
)

func TestSessionStoresOnlyOpaqueTokenHashAndEnforcesCSRFAndRevocation(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()
	user, err := store.CreateUser(ctx, "session@example.test")
	if err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}
	if err := store.VerifyEmail(ctx, user.ID); err != nil {
		t.Fatalf("VerifyEmail() error = %v", err)
	}
	credentials, err := store.CreateSession(ctx, user.ID, time.Hour, 24*time.Hour)
	if err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	if credentials.Token == "" || credentials.CSRFToken == "" || credentials.Token == credentials.CSRFToken {
		t.Fatal("session and CSRF credentials must be non-empty and distinct")
	}
	tokenHash := sha256.Sum256([]byte(credentials.Token))
	var storedHash string
	if err := store.db.QueryRowContext(ctx, `SELECT lower(hex(token_hash)) FROM web_sessions WHERE user_id = ?`, user.ID).Scan(&storedHash); err != nil {
		t.Fatalf("read stored session hash: %v", err)
	}
	if storedHash != hex.EncodeToString(tokenHash[:]) {
		t.Fatalf("stored token hash = %q, want SHA-256 digest", storedHash)
	}
	if resolved, err := store.ResolveSession(ctx, credentials.Token); err != nil || resolved.ID != user.ID {
		t.Fatalf("ResolveSession() = %#v, %v; want user %q", resolved, err, user.ID)
	}
	if err := store.CheckCSRF(ctx, credentials.Token, credentials.CSRFToken); err != nil {
		t.Fatalf("valid CSRF token rejected: %v", err)
	}
	if err := store.CheckCSRF(ctx, credentials.Token, "wrong"); err == nil {
		t.Fatal("wrong CSRF token was accepted")
	}
	if err := store.RevokeSession(ctx, credentials.Token); err != nil {
		t.Fatalf("RevokeSession() error = %v", err)
	}
	if _, err := store.ResolveSession(ctx, credentials.Token); err == nil {
		t.Fatal("revoked session was accepted")
	}
}
