package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestVersionCommandIdentifiesScaffold(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--version"}, &stdout, &stderr); code != 0 {
		t.Fatalf("run(--version) = %d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "build-only scaffold") {
		t.Fatalf("version output = %q", stdout.String())
	}
}

func TestDefaultCommandRefusesToServeSecrets(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(nil, &stdout, &stderr); code == 0 {
		t.Fatal("run() succeeded although the vault service is not implemented")
	}
	if !strings.Contains(stderr.String(), "refusing to serve or store secrets") {
		t.Fatalf("default error = %q", stderr.String())
	}
}
