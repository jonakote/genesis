package taskgraph

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

type fakeAdapter struct {
	calls []Invocation
	call  func(context.Context, Invocation) (string, error)
}

func (f *fakeAdapter) Call(ctx context.Context, invocation Invocation) (string, error) {
	f.calls = append(f.calls, invocation)
	if f.call != nil {
		return f.call(ctx, invocation)
	}
	return "output:" + invocation.Prompt, nil
}

func sequenceSteps(count int) []Step {
	steps := make([]Step, count)
	for i := range steps {
		steps[i] = Step{ID: fmt.Sprintf("node-%d", i+1), Title: "Step", Prompt: "instruction", Type: "tool_call", Position: i}
		if i > 0 {
			steps[i].DependsOn = []string{steps[i-1].ID}
		}
	}
	return steps
}

func linearSteps() []Step {
	return []Step{
		{ID: "node-1", Title: "First", Prompt: "do first", Type: "tool_call", Position: 0},
		{ID: "node-2", Title: "Second", Prompt: "do second", Type: "tool_call", Position: 1, DependsOn: []string{"node-1"}},
	}
}

func TestRunnerExecutesLinearStepsAndPassesPriorOutput(t *testing.T) {
	adapter := &fakeAdapter{}
	results, err := NewRunner(adapter).Execute(context.Background(), linearSteps())
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if len(results) != 2 || len(adapter.calls) != 2 {
		t.Fatalf("results/calls = %d/%d, want 2/2", len(results), len(adapter.calls))
	}
	if adapter.calls[0].PreviousOutput != "" || adapter.calls[1].PreviousOutput != "output:do first" {
		t.Fatalf("prior outputs passed to adapter = %#v", adapter.calls)
	}
	if results[0].Output != "output:do first" || results[1].Output != "output:do second" {
		t.Fatalf("results = %#v", results)
	}
}

func TestRunnerRejectsInvalidPlansBeforeAdapterCalls(t *testing.T) {
	cases := []struct {
		name   string
		mutate func([]Step) []Step
	}{
		{"branch", func(steps []Step) []Step { steps[1].DependsOn = nil; return steps }},
		{"position gap", func(steps []Step) []Step { steps[1].Position = 3; return steps }},
		{"unsupported node type", func(steps []Step) []Step { steps[0].Type = "human_approval"; return steps }},
		{"duplicate id", func(steps []Step) []Step { steps[1].ID = steps[0].ID; return steps }},
		{"empty plan", func([]Step) []Step { return nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			adapter := &fakeAdapter{}
			if _, err := NewRunner(adapter).Execute(context.Background(), tc.mutate(linearSteps())); !errors.Is(err, ErrInvalidPlan) {
				t.Fatalf("Execute() error = %v, want ErrInvalidPlan", err)
			}
			if len(adapter.calls) != 0 {
				t.Fatalf("adapter called for invalid plan: %#v", adapter.calls)
			}
		})
	}
}

func TestRunnerStopsAfterAdapterFailure(t *testing.T) {
	wantErr := errors.New("fake adapter failed")
	adapter := &fakeAdapter{call: func(_ context.Context, invocation Invocation) (string, error) {
		if invocation.StepID == "node-2" {
			return "", wantErr
		}
		return "first result", nil
	}}
	results, err := NewRunner(adapter).Execute(context.Background(), linearSteps())
	if !errors.Is(err, wantErr) {
		t.Fatalf("Execute() error = %v, want wrapped adapter error", err)
	}
	if len(adapter.calls) != 2 || len(results) != 1 || results[0].Output != "first result" {
		t.Fatalf("partial execution = calls %#v results %#v", adapter.calls, results)
	}
}

func TestRunnerRejectsOversizedAdapterOutput(t *testing.T) {
	adapter := &fakeAdapter{call: func(context.Context, Invocation) (string, error) {
		return strings.Repeat("x", maxStepOutputBytes+1), nil
	}}
	if _, err := NewRunner(adapter).Execute(context.Background(), linearSteps()); !errors.Is(err, ErrOutputTooLarge) {
		t.Fatalf("Execute() error = %v, want ErrOutputTooLarge", err)
	}
}

func TestRunnerRejectsAggregateInputBeforeCallingAdapter(t *testing.T) {
	steps := sequenceSteps(7)
	for i := range steps {
		steps[i].Prompt = strings.Repeat("x", maxStepInputBytes)
	}
	adapter := &fakeAdapter{}
	if _, err := NewRunner(adapter).Execute(context.Background(), steps); !errors.Is(err, ErrInvalidPlan) {
		t.Fatalf("Execute() error = %v, want ErrInvalidPlan", err)
	}
	if len(adapter.calls) != 0 {
		t.Fatalf("adapter called for oversized aggregate input: %d calls", len(adapter.calls))
	}
}

func TestRunnerCapsAggregateAdapterOutput(t *testing.T) {
	adapter := &fakeAdapter{call: func(context.Context, Invocation) (string, error) {
		return strings.Repeat("x", maxStepOutputBytes), nil
	}}
	results, err := NewRunner(adapter).Execute(context.Background(), sequenceSteps(20))
	if !errors.Is(err, ErrOutputTooLarge) {
		t.Fatalf("Execute() error = %v, want ErrOutputTooLarge", err)
	}
	if len(results) != maxTotalOutputBytes/maxStepOutputBytes || len(adapter.calls) != len(results)+1 {
		t.Fatalf("output limit results/calls = %d/%d", len(results), len(adapter.calls))
	}
}

func TestRunnerHonorsCancellationBeforeStarting(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	adapter := &fakeAdapter{}
	if _, err := NewRunner(adapter).Execute(ctx, linearSteps()); !errors.Is(err, context.Canceled) {
		t.Fatalf("Execute() error = %v, want context.Canceled", err)
	}
	if len(adapter.calls) != 0 {
		t.Fatalf("adapter called after cancellation: %#v", adapter.calls)
	}
}

func TestRunnerStopsBeforeNextStepWhenCancelledDuringRun(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	adapter := &fakeAdapter{call: func(_ context.Context, invocation Invocation) (string, error) {
		cancel()
		return "first result", nil
	}}
	results, err := NewRunner(adapter).Execute(ctx, linearSteps())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Execute() error = %v, want context.Canceled", err)
	}
	if len(adapter.calls) != 1 || len(results) != 1 || results[0].StepID != "node-1" {
		t.Fatalf("cancelled execution = calls %#v results %#v", adapter.calls, results)
	}
}

func TestRunnerRejectsResultWhenContextCancelsDuringFinalCall(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	adapter := &fakeAdapter{call: func(context.Context, Invocation) (string, error) {
		cancel()
		return "late result", nil
	}}
	results, err := NewRunner(adapter).Execute(ctx, linearSteps()[:1])
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Execute() error = %v, want context.Canceled", err)
	}
	if len(results) != 0 {
		t.Fatalf("cancelled final call returned results: %#v", results)
	}
}

func TestRunnerRequiresAdapter(t *testing.T) {
	if _, err := NewRunner(nil).Execute(context.Background(), linearSteps()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Execute() error = %v, want ErrUnavailable", err)
	}
}
