package identity

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestPasswordResetConsumesTokenAndRevokesSessions(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()
	user, err := store.CreateUser(ctx, "reset@example.test")
	if err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}
	if err := store.VerifyEmail(ctx, user.ID); err != nil {
		t.Fatalf("VerifyEmail() error = %v", err)
	}
	if err := store.SetPassword(ctx, user.ID, "an original secure password"); err != nil {
		t.Fatalf("SetPassword() error = %v", err)
	}
	session, err := store.CreateSession(ctx, user.ID, time.Hour, 24*time.Hour)
	if err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	token, err := store.StartPasswordReset(ctx, user.Email)
	if err != nil {
		t.Fatalf("StartPasswordReset() error = %v", err)
	}
	hash := sha256.Sum256([]byte(token))
	var stored string
	if err := store.db.QueryRowContext(ctx, `SELECT lower(hex(token_hash)) FROM account_tokens WHERE purpose='password_reset'`).Scan(&stored); err != nil {
		t.Fatalf("read reset token hash: %v", err)
	}
	if stored != fmt.Sprintf("%x", hash[:]) {
		t.Fatal("password reset token was not stored as a hash")
	}
	if err := store.CompletePasswordReset(ctx, token, "a different secure password"); err != nil {
		t.Fatalf("CompletePasswordReset() error = %v", err)
	}
	if _, err := store.AuthenticatePassword(ctx, user.Email, "an original secure password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("old password error = %v, want invalid credentials", err)
	}
	if _, err := store.AuthenticatePassword(ctx, user.Email, "a different secure password"); err != nil {
		t.Fatalf("new password rejected: %v", err)
	}
	if _, err := store.ResolveSession(ctx, session.Token); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("pre-reset session error = %v, want invalid session", err)
	}
	if err := store.CompletePasswordReset(ctx, token, "another secure password"); !errors.Is(err, ErrInvalidVerification) {
		t.Fatalf("replayed reset token error = %v", err)
	}
}
