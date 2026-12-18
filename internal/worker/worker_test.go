package worker_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/develoFavour/relay/examples/hello"
	"github.com/develoFavour/relay/internal/domain"
	"github.com/develoFavour/relay/internal/engine"
	"github.com/develoFavour/relay/internal/metrics"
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

func scrapeWorkerMetrics(t *testing.T, m *metrics.Metrics) string {
	t.Helper()
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("metrics scrape status = %d, want 200", rec.Code)
	}
	return rec.Body.String()
}

// metricValue reads one unlabeled or labeled sample from Prometheus text.
func metricValue(t *testing.T, body, sample string) float64 {
	t.Helper()
	wantPrefix := sample + " "
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, wantPrefix) {
			v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimPrefix(line, wantPrefix)), 64)
			if err != nil {
				t.Fatalf("parse sample %q: %v", line, err)
			}
			return v
		}
	}
	t.Fatalf("sample %q not found in metrics:\n%s", sample, body)
	return 0
}

func waitCompleted(t *testing.T, st *memory.Store, id uuid.UUID, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		got, err := st.GetExecution(context.Background(), id)
		if err != nil {
			t.Fatalf("get execution: %v", err)
		}
		if got.Status == domain.StatusCompleted {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("execution did not complete within %s", timeout)
}

func TestWorkerRecordsTaskAndExecutionMetrics(t *testing.T) {
	t.Parallel()

	st := memory.New()
	reg := engine.NewRegistry()
	if err := hello.Register(reg); err != nil {
		t.Fatalf("register hello: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := metrics.New()
	eng := engine.New(st, reg, log, engine.Config{Metrics: m})
	pool := worker.New(st, eng, log, worker.Config{
		WorkerID:     "metrics-worker",
		Concurrency:  1,
		Lease:        200 * time.Millisecond,
		PollInterval: 5 * time.Millisecond,
		Metrics:      m,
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
		Workflow: "hello", Version: 1, Input: json.RawMessage(`{"name":"metrics"}`),
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	waitCompleted(t, st, exec.ID, 5*time.Second)

	body := scrapeWorkerMetrics(t, m)
	if got := metricValue(t, body, `relay_executions_total{status="completed",workflow="hello"}`); got != 1 {
		t.Fatalf("completed executions metric = %v, want 1", got)
	}
	if got := metricValue(t, body, `relay_tasks_claimed_total{kind="activity"}`); got != 1 {
		t.Fatalf("activity claims = %v, want 1", got)
	}
	if got := metricValue(t, body, `relay_tasks_claimed_total{kind="workflow"}`); got < 2 {
		t.Fatalf("workflow claims = %v, want at least 2 (initial + post-activity replay)", got)
	}
	if got := metricValue(t, body, `relay_task_duration_seconds_count{kind="activity"}`); got != 1 {
		t.Fatalf("activity duration observations = %v, want 1", got)
	}
	if got := metricValue(t, body, `relay_task_duration_seconds_count{kind="workflow"}`); got < 2 {
		t.Fatalf("workflow duration observations = %v, want at least 2", got)
	}
}

func TestWorkerRecordsRetryMetrics(t *testing.T) {
	t.Parallel()

	st := memory.New()
	reg := engine.NewRegistry()
	var attempts atomic.Int32
	if err := reg.RegisterActivity("flaky.work", func(context.Context, sdk.ActivityInput) (any, error) {
		if attempts.Add(1) <= 2 {
			return nil, errors.New("transient failure")
		}
		return "ok", nil
	}); err != nil {
		t.Fatalf("register activity: %v", err)
	}
	if err := reg.RegisterWorkflow("flaky", 1, func(ctx *sdk.Context, _ json.RawMessage) (any, error) {
		if err := ctx.Activity("flaky.work", nil).Get(nil); err != nil {
			return nil, err
		}
		return "ok", nil
	}); err != nil {
		t.Fatalf("register workflow: %v", err)
	}

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := metrics.New()
	eng := engine.New(st, reg, log, engine.Config{Metrics: m, MaxAttempts: 5})
	pool := worker.New(st, eng, log, worker.Config{
		WorkerID:     "retry-worker",
		Concurrency:  1,
		Lease:        500 * time.Millisecond,
		PollInterval: 5 * time.Millisecond,
		Metrics:      m,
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

	exec, err := eng.Start(ctx, engine.StartRequest{Workflow: "flaky", Version: 1})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	waitCompleted(t, st, exec.ID, 8*time.Second)

	body := scrapeWorkerMetrics(t, m)
	if got := metricValue(t, body, `relay_task_retries_total{kind="activity"}`); got != 2 {
		t.Fatalf("activity retries = %v, want 2", got)
	}
	if got := metricValue(t, body, `relay_tasks_claimed_total{kind="activity"}`); got != 3 {
		t.Fatalf("activity claims = %v, want 3 attempts", got)
	}
	if got := metricValue(t, body, `relay_executions_total{status="completed",workflow="flaky"}`); got != 1 {
		t.Fatalf("completed flaky executions = %v, want 1", got)
	}
}

func TestWorkerRecordsExpiredLeaseMetric(t *testing.T) {
	t.Parallel()

	st := memory.New()
	reg := engine.NewRegistry()
	if err := hello.Register(reg); err != nil {
		t.Fatalf("register hello: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := metrics.New()
	eng := engine.New(st, reg, log, engine.Config{Metrics: m})
	ctx := context.Background()

	exec, err := eng.Start(ctx, engine.StartRequest{Workflow: "hello", Version: 1})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	// Lease the workflow task as a worker that then stalls: its lease expires
	// and the pool's reaper must requeue it and count the expiry.
	claimed, err := st.ClaimTask(ctx, domain.TaskWorkflow, "stalled-worker", 30*time.Millisecond)
	if err != nil || claimed == nil {
		t.Fatalf("claim task: task=%v err=%v", claimed, err)
	}

	pool := worker.New(st, eng, log, worker.Config{
		WorkerID:     "reaper-worker",
		Concurrency:  1,
		Lease:        200 * time.Millisecond,
		PollInterval: 5 * time.Millisecond,
		Metrics:      m,
	})
	runCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		pool.Run(runCtx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})

	waitCompleted(t, st, exec.ID, 5*time.Second)
	body := scrapeWorkerMetrics(t, m)
	if got := metricValue(t, body, `relay_leases_expired_total`); got != 1 {
		t.Fatalf("expired leases metric = %v, want 1", got)
	}
	if got := metricValue(t, body, `relay_executions_total{status="completed",workflow="hello"}`); got != 1 {
		t.Fatalf("completed hello executions = %v, want 1", got)
	}
}
