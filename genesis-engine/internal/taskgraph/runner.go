package taskgraph

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	maxSteps            = 100
	maxStepTitleBytes   = 512
	maxStepInputBytes   = 20 << 10
	maxTotalInputBytes  = 128 << 10
	maxStepOutputBytes  = 16 << 10
	maxTotalOutputBytes = 256 << 10
)

var (
	ErrInvalidPlan    = errors.New("invalid task graph plan")
	ErrUnavailable    = errors.New("task graph executor unavailable")
	ErrOutputTooLarge = errors.New("task adapter output exceeds size limit")
)

// Step is one persisted, ordered task-graph instruction.
type Step struct {
	ID        string
	Title     string
	Prompt    string
	Type      string
	Position  int
	DependsOn []string
}

// Invocation is the bounded context supplied to one adapter call.
type Invocation struct {
	StepID         string
	Title          string
	Prompt         string
	PreviousOutput string
}

// Adapter executes one instruction. Implementations must honor context
// cancellation and must not retain invocation data after Call returns.
type Adapter interface {
	Call(context.Context, Invocation) (string, error)
}

// Result contains the in-memory result of one completed step.
type Result struct {
	StepID string `json:"step_id"`
	Title  string `json:"title"`
	Output string `json:"output"`
}

// Executor executes a validated linear plan. Production services must inject
// an explicitly approved adapter; genesisd does not configure one by default.
type Executor interface {
	Execute(context.Context, []Step) ([]Result, error)
}

// Runner validates and sequentially dispatches a linear plan to one adapter.
type Runner struct {
	adapter Adapter
}

func NewRunner(adapter Adapter) *Runner { return &Runner{adapter: adapter} }

func (runner *Runner) Execute(ctx context.Context, steps []Step) ([]Result, error) {
	if runner == nil || runner.adapter == nil {
		return nil, ErrUnavailable
	}
	if err := validatePlan(steps); err != nil {
		return nil, err
	}
	results := make([]Result, 0, len(steps))
	previousOutput := ""
	totalOutputBytes := 0
	for i, step := range steps {
		if err := ctx.Err(); err != nil {
			return results, err
		}
		output, err := runner.adapter.Call(ctx, Invocation{
			StepID: step.ID, Title: step.Title, Prompt: step.Prompt,
			PreviousOutput: previousOutput,
		})
		if err != nil {
			return results, fmt.Errorf("execute task step %q: %w", step.ID, err)
		}
		if err := ctx.Err(); err != nil && i == len(steps)-1 {
			return results, err
		}
		if !utf8.ValidString(output) || len(output) > maxStepOutputBytes {
			return results, ErrOutputTooLarge
		}
		totalOutputBytes += len(output)
		if totalOutputBytes > maxTotalOutputBytes {
			return results, ErrOutputTooLarge
		}
		results = append(results, Result{StepID: step.ID, Title: step.Title, Output: output})
		previousOutput = output
	}
	return results, nil
}

func validatePlan(steps []Step) error {
	if len(steps) == 0 || len(steps) > maxSteps {
		return fmt.Errorf("%w: step count must be between 1 and %d", ErrInvalidPlan, maxSteps)
	}
	seen := make(map[string]struct{}, len(steps))
	totalInputBytes := 0
	for i, step := range steps {
		if strings.TrimSpace(step.ID) == "" || len(step.ID) > 128 {
			return fmt.Errorf("%w: step %d has invalid id", ErrInvalidPlan, i)
		}
		if _, exists := seen[step.ID]; exists {
			return fmt.Errorf("%w: duplicate step id", ErrInvalidPlan)
		}
		seen[step.ID] = struct{}{}
		if strings.TrimSpace(step.Title) == "" || len(step.Title) > maxStepTitleBytes || !utf8.ValidString(step.Title) {
			return fmt.Errorf("%w: step %d has invalid title", ErrInvalidPlan, i)
		}
		if strings.TrimSpace(step.Prompt) == "" || len(step.Prompt) > maxStepInputBytes || !utf8.ValidString(step.Prompt) {
			return fmt.Errorf("%w: step %d has invalid instructions", ErrInvalidPlan, i)
		}
		totalInputBytes += len(step.Prompt)
		if totalInputBytes > maxTotalInputBytes {
			return fmt.Errorf("%w: aggregate instructions exceed size limit", ErrInvalidPlan)
		}
		if step.Type != "tool_call" || step.Position != i {
			return fmt.Errorf("%w: only ordered tool_call nodes are supported", ErrInvalidPlan)
		}
		if i == 0 {
			if len(step.DependsOn) != 0 {
				return fmt.Errorf("%w: first step must not have dependencies", ErrInvalidPlan)
			}
		} else if len(step.DependsOn) != 1 || step.DependsOn[0] != steps[i-1].ID {
			return fmt.Errorf("%w: steps must depend only on their immediate predecessor", ErrInvalidPlan)
		}
	}
	return nil
}
