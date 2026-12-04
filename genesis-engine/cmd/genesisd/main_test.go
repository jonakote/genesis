package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunInitOrgReportsCorruptDatabaseRecovery(t *testing.T) {
	home := t.TempDir()
	orgDir := filepath.Join(home, "orgs", "org_recover")
	if err := os.MkdirAll(orgDir, 0o700); err != nil {
		t.Fatalf("create org directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(orgDir, "state.db"), []byte("not a sqlite database"), 0o600); err != nil {
		t.Fatalf("write corrupt database fixture: %v", err)
	}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"init-org", "--home", home, "--org-id", "org_recover"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run() exit code = %d, stderr = %q", code, stderr.String())
	}
	if !bytes.Contains(stderr.Bytes(), []byte("corrupt database quarantined")) {
		t.Fatalf("stderr = %q, want corruption recovery warning", stderr.String())
	}
}

func TestRunInitOrgCreatesOrgStore(t *testing.T) {
	home := t.TempDir()
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"init-org", "--home", home, "--org-id", "org_cli"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run() exit code = %d, stderr = %q", code, stderr.String())
	}
	if got, want := stdout.String(), "org ready: org_cli\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(home, "orgs", "org_cli", "state.db")); err != nil {
		t.Fatalf("state.db not created: %v", err)
	}
}

func TestRunInitOrgRejectsInvalidOrgID(t *testing.T) {
	home := t.TempDir()
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"init-org", "--home", home, "--org-id", "../outside"}, &stdout, &stderr)
	if code == 0 {
		t.Fatal("run() exit code = 0, want failure for invalid org ID")
	}
	if _, err := os.Stat(filepath.Join(home, "outside")); !os.IsNotExist(err) {
		t.Fatalf("invalid org ID created outside entry: %v", err)
	}
}

func TestRunBootstrapCreatesInitialOwnerWithoutEchoingPassword(t *testing.T) {
	home := t.TempDir()
	password := "a bootstrap password with length"
	input := strings.NewReader(password + "\n" + password + "\n")
	var stdout, stderr bytes.Buffer
	args := []string{"bootstrap", "--home", home, "--email", "owner@example.test", "--org-name", "Genesis", "--password-stdin"}
	code := runWithIO(context.Background(), args, input, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("bootstrap exit code = %d stderr=%q", code, stderr.String())
	}
	if strings.Contains(stdout.String()+stderr.String(), password) {
		t.Fatal("bootstrap command echoed the password")
	}
	if _, err := os.Stat(filepath.Join(home, "identity.db")); err != nil {
		t.Fatalf("identity database was not created: %v", err)
	}
	orgs, err := filepath.Glob(filepath.Join(home, "orgs", "org_*", "state.db"))
	if err != nil || len(orgs) != 1 {
		t.Fatalf("initialized organization stores = %v, err=%v; want one", orgs, err)
	}
}

func TestValidateServeAddressRequiresLoopbackForInsecureHTTP(t *testing.T) {
	for _, addr := range []string{":8080", "0.0.0.0:8080", "192.0.2.4:8080"} {
		if err := validateServeAddress(addr, true); err == nil {
			t.Errorf("validateServeAddress(%q, insecure=true) succeeded; want error", addr)
		}
	}
	for _, addr := range []string{"127.0.0.1:8080", "[::1]:8080", "localhost:8080"} {
		if err := validateServeAddress(addr, true); err != nil {
			t.Errorf("validateServeAddress(%q, insecure=true) error = %v", addr, err)
		}
	}
	if err := validateServeAddress("0.0.0.0:8080", false); err != nil {
		t.Fatalf("secure-cookie deployment address was rejected: %v", err)
	}
}

func TestRunServeDemoModeRequiresLoopbackInsecureHTTP(t *testing.T) {
	var stdout, stderr bytes.Buffer
	args := []string{"--home", t.TempDir(), "--demo-mode", "--addr", "0.0.0.0:8080", "--allow-insecure-loopback-http"}
	code := runServe(context.Background(), args, &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "demo mode requires loopback binding") {
		t.Fatalf("runServe() code=%d stderr=%q; want loopback-only demo rejection", code, stderr.String())
	}
}

func TestRunServeRejectsInvalidOIDCProviderConfig(t *testing.T) {
	t.Setenv("GENESIS_OIDC_PROVIDERS", `[{"id":"broken","issuer":"http://issuer.example.test"}]`)
	var stdout, stderr bytes.Buffer
	code := runServe(context.Background(), []string{"--home", t.TempDir()}, &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "invalid OIDC provider configuration") {
		t.Fatalf("runServe() code=%d stderr=%q", code, stderr.String())
	}
}

func TestRunServeRejectsRelativeWorkerAdapterCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	args := []string{"--home", t.TempDir(), "--worker-adapter-cmd", "relative/adapter.sh"}
	code := runServe(context.Background(), args, &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "--worker-adapter-cmd must be an absolute path") {
		t.Fatalf("runServe() code=%d stderr=%q; want absolute-path rejection", code, stderr.String())
	}
}

func TestRunServeRejectsWorkerAdapterForNonLoopbackOrDemo(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"non-loopback", []string{"--home", t.TempDir(), "--addr", "0.0.0.0:8081", "--worker-adapter-cmd", "/bin/true"}, "requires a loopback listen address"},
		{"demo mode", []string{"--home", t.TempDir(), "--demo-mode", "--allow-insecure-loopback-http", "--worker-adapter-cmd", "/bin/true"}, "cannot be used with --demo-mode"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := runServe(context.Background(), tc.args, &stdout, &stderr)
			if code != 2 || !strings.Contains(stderr.String(), tc.want) {
				t.Fatalf("runServe() code=%d stderr=%q; want %q", code, stderr.String(), tc.want)
			}
		})
	}
}

func TestReadConfirmedPasswordRejectsOverlongStdinLine(t *testing.T) {
	long := strings.Repeat("x", 1025)
	input := strings.NewReader(long + "\n" + long + "\n")
	var stderr bytes.Buffer
	if _, err := readConfirmedPassword(input, &stderr, true); err == nil {
		t.Fatal("readConfirmedPassword accepted a password line above the 1024-byte limit")
	}
}

func TestReadConfirmedPasswordAcceptsMaximumStdinLine(t *testing.T) {
	password := strings.Repeat("x", 1024)
	input := strings.NewReader(password + "\n" + password + "\n")
	got, err := readConfirmedPassword(input, &bytes.Buffer{}, true)
	if err != nil {
		t.Fatalf("readConfirmedPassword() error = %v", err)
	}
	if got != password {
		t.Fatal("readConfirmedPassword() returned a different password")
	}
}
