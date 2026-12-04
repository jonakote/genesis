package identity

import (
	"context"
	"errors"
	"testing"
)

func TestCreateOIDCUserRequiresVerifiedEmail(t *testing.T) {
	store, err := Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.CreateOIDCUser(context.Background(), "https://issuer.example.test", "subject-1", "new@example.test", false); !errors.Is(err, ErrEmailUnverified) {
		t.Fatalf("CreateOIDCUser() error = %v, want ErrEmailUnverified", err)
	}
}

func TestCreateOIDCUserDoesNotAutoLinkExistingEmail(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	existing, err := store.CreateLocalAccount(ctx, "same@example.test", "a sufficiently long password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateOIDCUser(ctx, "https://issuer.example.test", "external-subject", "same@example.test", true); !errors.Is(err, ErrOIDCEmailInUse) {
		t.Fatalf("CreateOIDCUser() error = %v, want ErrOIDCEmailInUse", err)
	}
	if got, err := store.FindOIDCUser(ctx, "https://issuer.example.test", "external-subject"); !errors.Is(err, ErrNotFound) || got.ID == existing.ID {
		t.Fatalf("existing email was incorrectly linked to OIDC subject: user=%+v err=%v", got, err)
	}
}

func TestExplicitOIDCLinkUsesIssuerAndSubject(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	user, err := store.CreateLocalAccount(ctx, "owner@example.test", "a sufficiently long password")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.LinkOIDCIdentity(ctx, user.ID, "https://issuer.example.test", "subject-1"); err != nil {
		t.Fatalf("LinkOIDCIdentity() error = %v", err)
	}
	linked, err := store.FindOIDCUser(ctx, "https://issuer.example.test", "subject-1")
	if err != nil || linked.ID != user.ID {
		t.Fatalf("FindOIDCUser() = %+v, %v; want user %s", linked, err, user.ID)
	}
	other, err := store.CreateLocalAccount(ctx, "other@example.test", "another sufficiently long password")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.LinkOIDCIdentity(ctx, other.ID, "https://issuer.example.test", "subject-1"); !errors.Is(err, ErrOIDCIdentityInUse) {
		t.Fatalf("LinkOIDCIdentity() conflict error = %v, want ErrOIDCIdentityInUse", err)
	}
}
