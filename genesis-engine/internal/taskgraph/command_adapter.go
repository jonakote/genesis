package taskgraph

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// CommandAdapter executes one task-graph step by running an operator-chosen
// local executable as a subprocess. This is NOT a security sandbox: it runs
// with the engine process's OS user, filesystem, and network privileges. Only
// configure a trusted local executable; do not expose it to untrusted or
// multi-tenant workloads. The invocation is sent as JSON on stdin; stdout is
// the step output. The subprocess receives an explicit minimal environment
// (PATH only) rather than inheriting engine secrets or configuration. The
// command may still read files or credentials available to the engine OS user;
// Genesis does not inject provider credentials into it.
type CommandAdapter struct {
	// Path is the executable to run. Required; the CLI requires an absolute path.
	Path string
	// Args are extra arguments passed before the invocation JSON is written
	// to stdin.
	Args []string
}

type commandInvocationPayload struct {
	StepID         string `json:"step_id"`
	Title          string `json:"title"`
	Prompt         string `json:"prompt"`
	PreviousOutput string `json:"previous_output"`
}

type boundedCommandOutput struct {
	buffer    bytes.Buffer
	limit     int
	cancel    context.CancelFunc
	exceeded  bool
	truncated bool
}

func (output *boundedCommandOutput) Write(p []byte) (int, error) {
	inputLen := len(p)
	remaining := output.limit - output.buffer.Len()
	if remaining > inputLen {
		_, _ = output.buffer.Write(p)
		return inputLen, nil
	}
	if remaining > 0 {
		_, _ = output.buffer.Write(p[:remaining])
	}
	if inputLen > remaining {
		output.truncated = true
		if output.cancel != nil && !output.exceeded {
			output.exceeded = true
			output.cancel()
		}
	}
	return inputLen, nil
}

func (output *boundedCommandOutput) String() string {
	text := output.buffer.String()
	if output.truncated {
		text += " [truncated]"
	}
	return text
}

func (adapter *CommandAdapter) Call(ctx context.Context, invocation Invocation) (string, error) {
	if adapter == nil || strings.TrimSpace(adapter.Path) == "" {
		return "", errors.New("command adapter: no worker command configured")
	}
	payload, err := json.Marshal(commandInvocationPayload{
		StepID:         invocation.StepID,
		Title:          invocation.Title,
		Prompt:         invocation.Prompt,
		PreviousOutput: invocation.PreviousOutput,
	})
	if err != nil {
		return "", fmt.Errorf("command adapter: encode invocation: %w", err)
	}

	callCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(callCtx, adapter.Path, adapter.Args...)
	cmd.Stdin = bytes.NewReader(payload)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
	// Run in its own process group and kill the whole group on cancellation,
	// so a grandchild cannot outlive the deadline or output cap.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 2 * time.Second
	stdout := &boundedCommandOutput{limit: maxStepOutputBytes, cancel: cancel}
	stderr := &boundedCommandOutput{limit: maxStepOutputBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	runErr := cmd.Run()
	if stdout.exceeded {
		return "", ErrOutputTooLarge
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if callCtx.Err() != nil {
		return "", callCtx.Err()
	}
	if runErr != nil {
		stderrText := strings.TrimSpace(stderr.String())
		if stderrText != "" {
			return "", fmt.Errorf("command adapter: %w: %s", runErr, stderrText)
		}
		return "", fmt.Errorf("command adapter: %w", runErr)
	}
	return stdout.buffer.String(), nil
}
