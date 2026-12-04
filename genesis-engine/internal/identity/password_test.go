package identity

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestPasswordAuthenticationRequiresVerifiedAccountAndNeverStoresPassword(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()

	user, err := store.CreateUser(ctx, "member@example.test")
	if err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}
	password := "correct horse battery staple"
	if err := store.SetPassword(ctx, user.ID, password); err != nil {
		t.Fatalf("SetPassword() error = %v", err)
	}
	if _, err := store.AuthenticatePassword(ctx, user.Email, password); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("unverified AuthenticatePassword() error = %v, want generic invalid credentials", err)
	}
	if err := store.VerifyEmail(ctx, user.ID); err != nil {
		t.Fatalf("VerifyEmail() error = %v", err)
	}
	authenticated, err := store.AuthenticatePassword(ctx, "MEMBER@example.test", password)
	if err != nil {
		t.Fatalf("AuthenticatePassword() error = %v", err)
	}
	if authenticated.ID != user.ID {
		t.Fatalf("authenticated user ID = %q, want %q", authenticated.ID, user.ID)
	}
	if _, err := store.AuthenticatePassword(ctx, user.Email, "wrong password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong-password error = %v, want generic invalid credentials", err)
	}
	var stored string
	if err := store.db.QueryRowContext(ctx, `SELECT phc_hash FROM password_credentials WHERE user_id = ?`, user.ID).Scan(&stored); err != nil {
		t.Fatalf("read password credential: %v", err)
	}
	if stored == password || !strings.HasPrefix(stored, "$argon2id$") {
		t.Fatalf("stored password credential is not an Argon2id PHC hash: %q", stored)
	}
}
