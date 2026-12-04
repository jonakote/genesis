package identity

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"testing"
)

func TestRegistrationCreatesAccountOnlyAfterOneUseVerification(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()
	password := "a strong registration password"
	token, err := store.StartRegistration(ctx, "new@example.test", password)
	if err != nil {
		t.Fatalf("StartRegistration() error = %v", err)
	}
	var users int
	if err := store.db.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&users); err != nil {
		t.Fatalf("count users: %v", err)
	}
	if users != 0 {
		t.Fatalf("users before verification = %d, want 0", users)
	}
	hash := sha256.Sum256([]byte(token))
	var stored string
	if err := store.db.QueryRowContext(ctx, `SELECT lower(hex(verification_token_hash)) FROM pending_registrations`).Scan(&stored); err != nil {
		t.Fatalf("read pending token hash: %v", err)
	}
	if stored != fmt.Sprintf("%x", hash[:]) {
		t.Fatal("verification token was not stored as a hash")
	}
	user, err := store.CompleteRegistration(ctx, token)
	if err != nil {
		t.Fatalf("CompleteRegistration() error = %v", err)
	}
	if _, err := store.AuthenticatePassword(ctx, user.Email, password); err != nil {
		t.Fatalf("registered account could not authenticate: %v", err)
	}
	if _, err := store.CompleteRegistration(ctx, token); !errors.Is(err, ErrInvalidVerification) {
		t.Fatalf("replayed registration token error = %v, want ErrInvalidVerification", err)
	}
}
