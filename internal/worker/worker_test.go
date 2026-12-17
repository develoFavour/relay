package worker_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/develoFavour/relay/examples/hello"
	"github.com/develoFavour/relay/internal/domain"
	"github.com/develoFavour/relay/internal/engine"
	"github.com/develoFavour/relay/internal/store/memory"
	"github.com/develoFavour/relay/internal/worker"
	"github.com/develoFavour/relay/sdk"
	"github.com/google/uuid"
)

// TestPoolCompletesWorkflow runs the real worker loops against the
// in-memory store and waits for the execution to finish.
func TestPoolCompletesWorkflow(t *testing.T) {
	t.Parallel()

	st := memory.New()
	reg := engine.NewRegistry()
	if err := hello.Register(reg); err != nil {
		t.Fatalf("register example: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := engine.New(st, reg, log, engine.Config{})

	pool := worker.New(st, eng, log, worker.Config{
		WorkerID:     "test-worker",
		Concurrency:  2,
		Lease:        5 * time.Second,
		PollInterval: 5 * time.Millisecond,
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		pool.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})

	exec, err := eng.Start(ctx, engine.StartRequest{
		Workflow: hello.WorkflowName,
		Version:  hello.WorkflowVersion,
		Input:    json.RawMessage(`{"name":"worker"}`),
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		got, err := st.GetExecution(ctx, exec.ID)
		if err != nil {
			t.Fatalf("get execution: %v", err)
		}
		if got.Status == domain.StatusCompleted {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("execution did not complete within the deadline")
}

// TestPoolRunsDurableTimer proves the timer loop: a workflow sleeping past
// its scheduled wake-up resumes and completes.
func TestPoolRunsDurableTimer(t *testing.T) {
	t.Parallel()

	st := memory.New()
	reg := engine.NewRegistry()
	if err := reg.RegisterWorkflow("sleepy", 1, func(ctx *sdk.Context, _ json.RawMessage) (any, error) {
		if err := ctx.Sleep(20 * time.Millisecond); err != nil {
			return nil, err
		}
		return "woke up", nil
	}); err != nil {
		t.Fatalf("register workflow: %v", err)
	}

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := engine.New(st, reg, log, engine.Config{})
	pool := worker.New(st, eng, log, worker.Config{
		WorkerID:     "timer-worker",
		Concurrency:  1,
		Lease:        5 * time.Second,
		PollInterval: 5 * time.Millisecond,
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		pool.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})

	exec, err := eng.Start(ctx, engine.StartRequest{Workflow: "sleepy", Version: 1})
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		got, err := st.GetExecution(ctx, exec.ID)
		if err != nil {
			t.Fatalf("get execution: %v", err)
		}
		if got.Status == domain.StatusCompleted {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("execution did not complete within the deadline")
}

// TestHeartbeatKeepsLongActivityLeased proves that a task running longer
// than its lease is not requeued (and re-executed) while heartbeats renew
// the lease. Without heartbeats the reaper reclaims it and a second worker
// runs the activity concurrently.
func TestHeartbeatKeepsLongActivityLeased(t *testing.T) {
	t.Parallel()

	st := memory.New()
	reg := engine.NewRegistry()
	var runs atomic.Int32

	if err := reg.RegisterWorkflow("slow", 1, func(ctx *sdk.Context, _ json.RawMessage) (any, error) {
		return nil, ctx.Activity("slow.work", nil).Get(nil)
	}); err != nil {
		t.Fatalf("register workflow: %v", err)
	}
	if err := reg.RegisterActivity("slow.work", func(ctx context.Context, _ sdk.ActivityInput) (any, error) {
		runs.Add(1)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(800 * time.Millisecond):
		}
		return nil, nil
	}); err != nil {
		t.Fatalf("register activity: %v", err)
	}

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := engine.New(st, reg, log, engine.Config{})

	// The activity outlives the lease; the reaper ticks every lease/2.
	pool := worker.New(st, eng, log, worker.Config{
		WorkerID:     "hb-worker",
		Concurrency:  2,
		Lease:        300 * time.Millisecond,
		PollInterval: 5 * time.Millisecond,
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		pool.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})

	exec, err := eng.Start(ctx, engine.StartRequest{Workflow: "slow", Version: 1})
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		got, err := st.GetExecution(ctx, exec.ID)
		if err != nil {
			t.Fatalf("get execution: %v", err)
		}
		if got.Status == domain.StatusCompleted {
			if n := runs.Load(); n != 1 {
				t.Fatalf("activity ran %d times, want 1 (lease was not kept alive)", n)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("execution did not complete within the deadline")
}

// TestPoolSurvivesPanics proves that a panic in workflow or activity code
// becomes a failed task/execution instead of terminating the worker process.
func TestPoolSurvivesPanics(t *testing.T) {
	t.Parallel()

	st := memory.New()
	reg := engine.NewRegistry()
	if err := reg.RegisterActivity("panic.activity", func(context.Context, sdk.ActivityInput) (any, error) {
		panic("activity exploded")
	}); err != nil {
		t.Fatalf("register activity: %v", err)
	}
	if err := reg.RegisterWorkflow("panic-activity", 1, func(ctx *sdk.Context, _ json.RawMessage) (any, error) {
		return nil, ctx.Activity("panic.activity", nil).Get(nil)
	}); err != nil {
		t.Fatalf("register workflow: %v", err)
	}
	if err := reg.RegisterWorkflow("panic-workflow", 1, func(*sdk.Context, json.RawMessage) (any, error) {
		panic("workflow exploded")
	}); err != nil {
		t.Fatalf("register workflow: %v", err)
	}
	if err := reg.RegisterWorkflow("healthy", 1, func(*sdk.Context, json.RawMessage) (any, error) {
		return "ok", nil
	}); err != nil {
		t.Fatalf("register workflow: %v", err)
	}

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := engine.New(st, reg, log, engine.Config{MaxAttempts: 1})
	pool := worker.New(st, eng, log, worker.Config{
		WorkerID:     "panic-worker",
		Concurrency:  1,
		Lease:        200 * time.Millisecond,
		PollInterval: 5 * time.Millisecond,
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		pool.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})

	waitStatus := func(id uuid.UUID, want domain.ExecutionStatus) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			got, err := st.GetExecution(ctx, id)
			if err != nil {
				t.Fatalf("get execution: %v", err)
			}
			if got.Status == want {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("execution did not reach %s within the deadline", want)
	}

	start := func(workflow string) uuid.UUID {
		t.Helper()
		exec, err := eng.Start(ctx, engine.StartRequest{Workflow: workflow, Version: 1})
		if err != nil {
			t.Fatalf("start %s: %v", workflow, err)
		}
		return exec.ID
	}

	waitStatus(start("panic-activity"), domain.StatusFailed)
	waitStatus(start("panic-workflow"), domain.StatusFailed)

	// The same pool is still healthy after both panics.
	waitStatus(start("healthy"), domain.StatusCompleted)
}
