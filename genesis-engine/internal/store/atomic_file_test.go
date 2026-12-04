package store

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestAtomicWriteTextRejectsSymlinkTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(outside, []byte("keep"), 0o600); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	link := filepath.Join(dir, "memory.md")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatalf("create symlink: %v", err)
	}
	if err := AtomicWriteText(link, "replace", AtomicWriteOptions{}); err == nil {
		t.Fatal("AtomicWriteText() error = nil, want symlink rejection")
	}
	got, err := os.ReadFile(outside)
	if err != nil {
		t.Fatalf("read outside file: %v", err)
	}
	if string(got) != "keep" {
		t.Fatalf("outside file content = %q, want unchanged", got)
	}
}

func TestAtomicWriteTextReplacesFileAndPreservesMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.md")
	if err := os.WriteFile(path, []byte("old value"), 0o640); err != nil {
		t.Fatalf("write initial file: %v", err)
	}

	if err := AtomicWriteText(path, "new value", AtomicWriteOptions{}); err != nil {
		t.Fatalf("AtomicWriteText() error = %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read replaced file: %v", err)
	}
	if string(got) != "new value" {
		t.Fatalf("file content = %q, want %q", got, "new value")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat replaced file: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o640 {
		t.Fatalf("file permissions = %04o, want 0640", got)
	}
}

func TestAtomicWriteTextCreatesPrivateFileByDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "steering.md")
	if err := AtomicWriteText(path, "new file", AtomicWriteOptions{}); err != nil {
		t.Fatalf("AtomicWriteText() error = %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat new file: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("new file permissions = %04o, want 0600", got)
	}
}

func TestAtomicWriteTextForcesSecretMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "credential.yaml")
	if err := AtomicWriteText(path, "credential: [REDACTED]", AtomicWriteOptions{Secret: true}); err != nil {
		t.Fatalf("AtomicWriteText() error = %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat secret file: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("secret file permissions = %04o, want 0600", got)
	}
}

func TestAtomicWriteTextFailurePreservesOriginalAndCleansTemp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "memory.md")
	if err := os.WriteFile(path, []byte("original"), 0o600); err != nil {
		t.Fatalf("write initial file: %v", err)
	}
	injected := errors.New("simulated interruption")
	err := atomicWriteText(path, "replacement", AtomicWriteOptions{}, func() error {
		return injected
	})
	if !errors.Is(err, injected) {
		t.Fatalf("atomicWriteText() error = %v, want injected error", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read original file: %v", err)
	}
	if string(got) != "original" {
		t.Fatalf("file after failed write = %q, want original content", got)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read directory: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "memory.md" {
		t.Fatalf("temporary file leaked after failure: entries = %v", entries)
	}
}
