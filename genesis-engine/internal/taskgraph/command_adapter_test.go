package taskgraph

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeTestScript(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "adapter.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatalf("write test script: %v", err)
	}
	return path
}

func TestCommandAdapterSendsInvocationAsJSONOnStdinAndReturnsStdout(t *testing.T) {
	script := writeTestScript(t, `cat`)
	adapter := &CommandAdapter{Path: script}

	output, err := adapter.Call(context.Background(), Invocation{
		StepID: "node-1", Title: "First", Prompt: "do first", PreviousOutput: "prior",
	})
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}

	var got struct {
		StepID         string `json:"step_id"`
		Title          string `json:"title"`
		Prompt         string `json:"prompt"`
		PreviousOutput string `json:"previous_output"`
	}
	if err := json.Unmarshal([]byte(output), &got); err != nil {
		t.Fatalf("output is not the echoed JSON invocation: %v (output=%q)", err, output)
	}
	if got.StepID != "node-1" || got.Title != "First" || got.Prompt != "do first" || got.PreviousOutput != "prior" {
		t.Fatalf("echoed invocation = %#v", got)
	}
}

func TestCommandAdapterDoesNotInheritProcessEnvironment(t *testing.T) {
	t.Setenv("GENESIS_TEST_SECRET", "should-not-leak")
	script := writeTestScript(t, `printf '%s' "secret=[$GENESIS_TEST_SECRET] path=[$PATH]"`)
	adapter := &CommandAdapter{Path: script}

	output, err := adapter.Call(context.Background(), Invocation{StepID: "node-1", Title: "t", Prompt: "p"})
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if strings.Contains(output, "should-not-leak") {
		t.Fatalf("adapter process inherited engine environment: %q", output)
	}
	if !strings.Contains(output, "secret=[]") {
		t.Fatalf("expected empty inherited secret env var, got %q", output)
	}
}

func TestCommandAdapterRejectsWhenNoCommandConfigured(t *testing.T) {
	adapter := &CommandAdapter{}
	if _, err := adapter.Call(context.Background(), Invocation{StepID: "node-1", Title: "t", Prompt: "p"}); err == nil {
		t.Fatal("Call() error = nil, want error for unconfigured adapter")
	}
}

func TestCommandAdapterHonorsContextTimeout(t *testing.T) {
	script := writeTestScript(t, `sleep 5`)
	adapter := &CommandAdapter{Path: script}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := adapter.Call(ctx, Invocation{StepID: "node-1", Title: "t", Prompt: "p"})
	if err == nil {
		t.Fatal("Call() error = nil, want timeout error")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Call() error = %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Call() did not stop promptly on timeout, took %s", elapsed)
	}
}

func TestCommandAdapterRejectsOversizedOutputAndStopsChild(t *testing.T) {
	script := writeTestScript(t, `head -c 100000 /dev/zero`)
	adapter := &CommandAdapter{Path: script}
	start := time.Now()
	_, err := adapter.Call(context.Background(), Invocation{StepID: "node-1", Title: "t", Prompt: "p"})
	if !errors.Is(err, ErrOutputTooLarge) {
		t.Fatalf("Call() error = %v, want ErrOutputTooLarge", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("adapter did not stop after output limit, took %s", elapsed)
	}
}

func TestCommandAdapterCapsStderrIncludedInErrors(t *testing.T) {
	script := writeTestScript(t, `head -c 100000 /dev/zero >&2; exit 3`)
	adapter := &CommandAdapter{Path: script}
	_, err := adapter.Call(context.Background(), Invocation{StepID: "node-1", Title: "t", Prompt: "p"})
	if err == nil {
		t.Fatal("Call() error = nil, want non-zero exit error")
	}
	if len(err.Error()) > maxStepOutputBytes+256 {
		t.Fatalf("error with stderr exceeded cap: %d bytes", len(err.Error()))
	}
}

func TestCommandAdapterWrapsNonZeroExitWithStderr(t *testing.T) {
	script := writeTestScript(t, `echo "boom" >&2; exit 3`)
	adapter := &CommandAdapter{Path: script}

	_, err := adapter.Call(context.Background(), Invocation{StepID: "node-1", Title: "t", Prompt: "p"})
	if err == nil {
		t.Fatal("Call() error = nil, want non-zero exit error")
	}
	if !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Call() error = %v, want stderr content included", err)
	}
}
