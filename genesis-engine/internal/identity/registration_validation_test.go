package identity

import (
	"context"
	"strings"
	"testing"
)

func TestStartRegistrationRejectsInvalidPasswordsBeforeHashingOrStoring(t *testing.T) {
	store, err := Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()
	for _, password := range []string{"too short", strings.Repeat("x", 1025), string([]byte{0xff, 0xfe})} {
		if _, err := store.StartRegistration(context.Background(), "invalid@example.test", password); err == nil {
			t.Errorf("StartRegistration() accepted password with %d bytes", len(password))
		}
	}
	var pending int
	if err := store.db.QueryRow(`SELECT count(*) FROM pending_registrations`).Scan(&pending); err != nil {
		t.Fatalf("count pending registrations: %v", err)
	}
	if pending != 0 {
		t.Fatalf("pending registration count = %d, want 0", pending)
	}
}
