package engine_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand"
	"testing"
	"time"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/develoFavour/relay/internal/engine"
	"github.com/develoFavour/relay/internal/store/memory"
	"github.com/develoFavour/relay/sdk"
)

// lifecycleScenario parameterizes a workflow wide enough to exercise every
// lifecycle path: activities, saga rollback, a durable timer, a signal wait,
// failure, and cancellation at arbitrary points.
type lifecycleScenario struct {
	Steps      int  `json:"steps"`
	SleepMs    int  `json:"sleepMs"`
	WaitSignal bool `json:"waitSignal"`
	Fail       bool `json:"fail"`
}

// TestStatusTransitionsAreLegal is a property test: for random workflow shapes
// and cancellation/signal timing, every projection status change emitted by
// the engine must be allowed by domain.ExecutionStatus.CanTransitionTo.
func TestStatusTransitionsAreLegal(t *testing.T) {
	t.Parallel()

	const seeds = 150
	for seed := range seeds {
		seed := seed
		rng := rand.New(rand.NewSource(int64(seed) + 1))

		sc := lifecycleScenario{
			Steps:      rng.Intn(4),
			WaitSignal: rng.Intn(2) == 0,
			Fail:       rng.Intn(3) == 0,
		}
		if rng.Intn(3) == 0 {
			sc.SleepMs = 2
		}
		input, err := json.Marshal(sc)
		if err != nil {
			t.Fatalf("encode scenario: %v", err)
		}

		// Build the engine with the generated workflow registered.
		st := memory.New()
		reg := engine.NewRegistry()
		if err := reg.RegisterActivity("prop.step", func(context.Context, sdk.ActivityInput) (any, error) {
			return nil, nil
		}); err != nil {
			t.Fatalf("register step: %v", err)
		}
		if err := reg.RegisterActivity("prop.undo", func(context.Context, sdk.ActivityInput) (any, error) {
			return nil, nil
		}); err != nil {
			t.Fatalf("register undo: %v", err)
		}
		if err := reg.RegisterWorkflow("prop.lifecycle", 1, lifecycleWorkflow); err != nil {
			t.Fatalf("register workflow: %v", err)
		}
		log := slog.New(slog.NewTextHandler(io.Discard, nil))
		eng := engine.New(st, reg, log, engine.Config{})

		ctx := context.Background()
		exec, err := eng.Start(ctx, engine.StartRequest{
			Workflow: "prop.lifecycle", Version: 1, Input: input,
		})
		if err != nil {
			t.Fatalf("seed %d: start: %v", seed, err)
		}

		cancelAt := -1
		if rng.Intn(2) == 0 {
			cancelAt = rng.Intn(12)
		}
		signalAt := rng.Intn(8)
		cancelled, signalHandled := false, false
		prev := exec.Status
		var trace []string

		observe := func(op string) domain.Execution {
			t.Helper()
			got, err := st.GetExecution(ctx, exec.ID)
			if err != nil {
				t.Fatalf("seed %d: get execution: %v", seed, err)
			}
			if got.Status != prev {
				if !prev.CanTransitionTo(got.Status) {
					t.Fatalf("seed %d: illegal transition %s -> %s after %s (scenario %+v, trace %v)",
						seed, prev, got.Status, op, sc, trace)
				}
				trace = append(trace, fmt.Sprintf("%s->%s(%s)", prev, got.Status, op))
				prev = got.Status
			}
			return got
		}

		// processOne claims and runs one ready task of any kind.
		processOne := func() bool {
			for _, kind := range []domain.TaskKind{domain.TaskWorkflow, domain.TaskActivity, domain.TaskTimer} {
				task, err := st.ClaimTask(ctx, kind, "property", time.Minute)
				if err != nil {
					t.Fatalf("seed %d: claim %s: %v", seed, kind, err)
				}
				if task == nil {
					continue
				}
				var perr error
				switch kind {
				case domain.TaskWorkflow:
					perr = eng.ProcessWorkflowTask(ctx, *task)
				case domain.TaskActivity:
					perr = eng.ProcessActivityTask(ctx, *task)
				case domain.TaskTimer:
					perr = eng.ProcessTimerTask(ctx, *task)
				}
				if perr != nil {
					t.Fatalf("seed %d: process %s task: %v (scenario %+v)", seed, kind, perr, sc)
				}
				if err := st.CompleteTask(ctx, task.ID); err != nil {
					t.Fatalf("seed %d: complete task: %v", seed, err)
				}
				return true
			}
			return false
		}

		idle := 0
		for iter := 0; iter < 300; iter++ {
			got := observe("checkpoint")
			if got.Status.Terminal() {
				break
			}

			if cancelAt >= 0 && iter >= cancelAt && !cancelled {
				cancelled = true
				if err := eng.Cancel(ctx, exec.ID, "property cancel"); err != nil {
					t.Fatalf("seed %d: cancel: %v", seed, err)
				}
				observe("cancel")
				continue
			}

			if sc.WaitSignal && !signalHandled && iter >= signalAt {
				signalHandled = true
				// Rejected while cancelling or terminal; otherwise accepted.
				if err := eng.Signal(ctx, exec.ID, "approval", json.RawMessage(`{"approved":true}`)); err != nil &&
					!errors.Is(err, domain.ErrInvalid) {
					t.Fatalf("seed %d: signal: %v", seed, err)
				}
				observe("signal")
				continue
			}

			if processOne() {
				observe("task")
				idle = 0
				continue
			}

			idle++
			if idle > 50 {
				t.Fatalf("seed %d: execution stuck at %s (scenario %+v, trace %v)",
					seed, got.Status, sc, trace)
			}
			// A delayed timer is simply not visible yet.
			time.Sleep(2 * time.Millisecond)
		}

		final := observe("final")
		if !final.Status.Terminal() {
			t.Fatalf("seed %d: execution did not terminate: %s (scenario %+v, trace %v)",
				seed, final.Status, sc, trace)
		}
	}
}

// lifecycleWorkflow is shared by the status property test.
func lifecycleWorkflow(ctx *sdk.Context, input json.RawMessage) (result any, err error) {
	var sc lifecycleScenario
	if err := json.Unmarshal(input, &sc); err != nil {
		return nil, err
	}
	saga := sdk.NewSaga(ctx)
	defer func() { err = saga.Compensate(err) }()

	for i := range sc.Steps {
		if err := ctx.Activity("prop.step", i).Get(nil); err != nil {
			return nil, err
		}
		step := i
		saga.OnRollback(func() error { return ctx.Activity("prop.undo", step).Get(nil) })
	}
	if sc.SleepMs > 0 {
		if err := ctx.Sleep(time.Duration(sc.SleepMs) * time.Millisecond); err != nil {
			return nil, err
		}
	}
	if sc.WaitSignal {
		var approval map[string]bool
		if err := ctx.WaitForSignal("approval").Get(&approval); err != nil {
			return nil, err
		}
		if !approval["approved"] {
			return nil, errors.New("rejected")
		}
	}
	if sc.Fail {
		return nil, errors.New("boom")
	}
	return "done", nil
}
