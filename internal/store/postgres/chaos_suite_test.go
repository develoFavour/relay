package postgres_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/develoFavour/relay/internal/chaos"
	"github.com/develoFavour/relay/internal/domain"
	"github.com/develoFavour/relay/internal/engine"
	"github.com/develoFavour/relay/internal/store/postgres"
	"github.com/develoFavour/relay/internal/worker"
	"github.com/develoFavour/relay/sdk"
	"github.com/google/uuid"
)

// This file is the chaos suite: failure scenarios exercised by the real
// worker pool against PostgreSQL. It lives in the postgres test package
// because these are the only database-backed tests and a package's tests run
// sequentially, while packages run in parallel. That keeps every test's
// truncate from racing another package against the same TEST_DATABASE_URL.

func chaosLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// startChaosPool runs a real worker pool for the duration of the test.
func startChaosPool(t *testing.T, st *postgres.Store, eng *engine.Engine, log *slog.Logger, concurrency int, lease time.Duration) {
	t.Helper()

	pool := worker.New(st, eng, log, worker.Config{
		WorkerID:     "chaos-worker",
		Concurrency:  concurrency,
		Lease:        lease,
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
}

func waitChaosExecution(t *testing.T, st *postgres.Store, id uuid.UUID, timeout time.Duration, what string, pred func(domain.Execution) bool) domain.Execution {
	t.Helper()

	deadline := time.Now().Add(timeout)
	var last domain.Execution
	for time.Now().Before(deadline) {
		got, err := st.GetExecution(context.Background(), id)
		if err != nil {
			t.Fatalf("get execution while waiting for %s: %v", what, err)
		}
		last = got
		if pred(got) {
			return got
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("execution did not reach %s within %s (last: status=%s error=%q)", what, timeout, last.Status, last.Error)
	return last
}

func waitChaosTerminal(t *testing.T, st *postgres.Store, id uuid.UUID, timeout time.Duration) domain.Execution {
	t.Helper()
	return waitChaosExecution(t, st, id, timeout, "terminal state", func(e domain.Execution) bool {
		return e.Status.Terminal()
	})
}

func chaosHistory(t *testing.T, st *postgres.Store, id uuid.UUID) []domain.Event {
	t.Helper()
	events, err := st.LoadEvents(context.Background(), id)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	return events
}

func countEventType(events []domain.Event, typ domain.EventType) int {
	n := 0
	for _, e := range events {
		if e.Type == typ {
			n++
		}
	}
	return n
}

func countCompletedActivity(t *testing.T, events []domain.Event, name string) int {
	t.Helper()
	n := 0
	for _, e := range events {
		if e.Type != domain.EventActivityCompleted {
			continue
		}
		p, err := domain.DecodePayload[domain.ActivityCompleted](e)
		if err != nil {
			t.Fatalf("decode completed payload: %v", err)
		}
		if p.Name == name {
			n++
		}
	}
	return n
}

// driveFirstWorkflowTask claims and processes the initial workflow task, as
// a worker would, so tests can take over from the activity task it schedules.
func driveFirstWorkflowTask(t *testing.T, st *postgres.Store, eng *engine.Engine) {
	t.Helper()
	ctx := context.Background()
	task, err := st.ClaimTask(ctx, domain.TaskWorkflow, "setup", time.Minute)
	if err != nil {
		t.Fatalf("claim workflow task: %v", err)
	}
	if task == nil {
		t.Fatal("no workflow task to claim")
	}
	if err := eng.ProcessWorkflowTask(ctx, *task); err != nil {
		t.Fatalf("process workflow task: %v", err)
	}
	if err := st.CompleteTask(ctx, task.ID); err != nil {
		t.Fatalf("complete workflow task: %v", err)
	}
}

// TestChaosReaperRecoversDeadWorkersTask simulates a worker that leases an
// activity task and dies before acking it. After the lease expires, the
// reaper must requeue the task and a live pool must finish the execution.
func TestChaosReaperRecoversDeadWorkersTask(t *testing.T) {
	st := newTestStore(t)
	log := chaosLogger()
	reg := engine.NewRegistry()

	var runs atomic.Int32
	if err := reg.RegisterWorkflow("chaos.recover", 1, func(ctx *sdk.Context, _ json.RawMessage) (any, error) {
		return nil, ctx.Activity("chaos.recover.work", nil).Get(nil)
	}); err != nil {
		t.Fatalf("register workflow: %v", err)
	}
	if err := reg.RegisterActivity("chaos.recover.work", func(context.Context, sdk.ActivityInput) (any, error) {
		runs.Add(1)
		return "recovered", nil
	}); err != nil {
		t.Fatalf("register activity: %v", err)
	}

	eng := engine.New(st, reg, log, engine.Config{})
	ctx := context.Background()
	exec, err := eng.Start(ctx, engine.StartRequest{Workflow: "chaos.recover", Version: 1})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	driveFirstWorkflowTask(t, st, eng)

	// The dead worker takes a short lease and never completes the task.
	dead, err := st.ClaimTask(ctx, domain.TaskActivity, "dead-worker", 100*time.Millisecond)
	if err != nil {
		t.Fatalf("claim activity as dead worker: %v", err)
	}
	if dead == nil {
		t.Fatal("dead worker claimed no activity task")
	}
	time.Sleep(220 * time.Millisecond) // lease has expired in the database

	startChaosPool(t, st, eng, log, 2, 300*time.Millisecond)

	got := waitChaosTerminal(t, st, exec.ID, 10*time.Second)
	if got.Status != domain.StatusCompleted {
		t.Fatalf("status = %s (error %q), want completed", got.Status, got.Error)
	}
	if n := runs.Load(); n != 1 {
		t.Fatalf("activity ran %d times, want 1", n)
	}
	events := chaosHistory(t, st, exec.ID)
	if n := countEventType(events, domain.EventActivityCompleted); n != 1 {
		t.Fatalf("ActivityCompleted events = %d, want 1", n)
	}
	if n := countEventType(events, domain.EventWorkflowCompleted); n != 1 {
		t.Fatalf("WorkflowCompleted events = %d, want 1", n)
	}
}

// TestChaosDuplicateDeliveryDedup simulates a stalled worker that already
// recorded an activity outcome but never acked its task. The task is
// redelivered and the activity body runs twice, but the dedup ledger must keep
// exactly one ActivityCompleted event in history.
func TestChaosDuplicateDeliveryDedup(t *testing.T) {
	st := newTestStore(t)
	log := chaosLogger()
	reg := engine.NewRegistry()

	var runs atomic.Int32
	if err := reg.RegisterWorkflow("chaos.dedup", 1, func(ctx *sdk.Context, _ json.RawMessage) (any, error) {
		if err := ctx.Activity("chaos.a", nil).Get(nil); err != nil {
			return nil, err
		}
		if err := ctx.WaitForSignal("finish").Get(nil); err != nil {
			return nil, err
		}
		return "done", nil
	}); err != nil {
		t.Fatalf("register workflow: %v", err)
	}
	if err := reg.RegisterActivity("chaos.a", func(context.Context, sdk.ActivityInput) (any, error) {
		runs.Add(1)
		return "a-result", nil
	}); err != nil {
		t.Fatalf("register activity: %v", err)
	}

	eng := engine.New(st, reg, log, engine.Config{})
	ctx := context.Background()
	exec, err := eng.Start(ctx, engine.StartRequest{Workflow: "chaos.dedup", Version: 1})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	driveFirstWorkflowTask(t, st, eng)

	// Stale worker claims the activity, runs it and records the outcome,
	// then stalls before completing the task row.
	stale, err := st.ClaimTask(ctx, domain.TaskActivity, "stale-worker", 100*time.Millisecond)
	if err != nil {
		t.Fatalf("claim activity: %v", err)
	}
	if stale == nil {
		t.Fatal("stale worker claimed no activity task")
	}
	if err := eng.ProcessActivityTask(ctx, *stale); err != nil {
		t.Fatalf("stale worker process activity: %v", err)
	}
	time.Sleep(220 * time.Millisecond) // lease expires, task will be requeued

	startChaosPool(t, st, eng, log, 2, 300*time.Millisecond)

	// Wait for the redelivery to run the activity body a second time.
	deadline := time.Now().Add(10 * time.Second)
	for runs.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if runs.Load() != 2 {
		t.Fatalf("activity ran %d times, want 2 (one original + one redelivery)", runs.Load())
	}

	// The execution is still waiting on its signal (non-terminal), so the
	// duplicate went through the dedup ledger rather than the terminal guard.
	mid := waitChaosExecution(t, st, exec.ID, 2*time.Second, "waiting", func(e domain.Execution) bool {
		return e.Status == domain.StatusWaiting
	})
	if mid.Status != domain.StatusWaiting {
		t.Fatalf("status = %s, want waiting", mid.Status)
	}
	events := chaosHistory(t, st, exec.ID)
	if n := countCompletedActivity(t, events, "chaos.a"); n != 1 {
		t.Fatalf("ActivityCompleted(chaos.a) = %d, want 1 after duplicate delivery", n)
	}

	if err := eng.Signal(ctx, exec.ID, "finish", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("signal: %v", err)
	}
	got := waitChaosTerminal(t, st, exec.ID, 10*time.Second)
	if got.Status != domain.StatusCompleted {
		t.Fatalf("status = %s (error %q), want completed", got.Status, got.Error)
	}
	events = chaosHistory(t, st, exec.ID)
	if n := countCompletedActivity(t, events, "chaos.a"); n != 1 {
		t.Fatalf("ActivityCompleted(chaos.a) = %d after completion, want 1", n)
	}
}

// TestChaosInjectedFailureRetriesThenSucceeds proves that a transient
// injected failure is retried after backoff and the workflow still completes.
func TestChaosInjectedFailureRetriesThenSucceeds(t *testing.T) {
	st := newTestStore(t)
	log := chaosLogger()
	reg := engine.NewRegistry()

	var runs atomic.Int32
	if err := reg.RegisterWorkflow("chaos.retry", 1, func(ctx *sdk.Context, _ json.RawMessage) (any, error) {
		return nil, ctx.Activity("chaos.flaky", nil).Get(nil)
	}); err != nil {
		t.Fatalf("register workflow: %v", err)
	}
	if err := reg.RegisterActivity("chaos.flaky", func(context.Context, sdk.ActivityInput) (any, error) {
		runs.Add(1)
		return "ok", nil
	}); err != nil {
		t.Fatalf("register activity: %v", err)
	}

	ctl := chaos.New()
	ctl.Set(chaos.Snapshot{FailActivities: 1})
	eng := engine.New(st, reg, log, engine.Config{Chaos: ctl})
	startChaosPool(t, st, eng, log, 2, 400*time.Millisecond)

	start := time.Now()
	exec, err := eng.Start(context.Background(), engine.StartRequest{Workflow: "chaos.retry", Version: 1})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	got := waitChaosTerminal(t, st, exec.ID, 10*time.Second)
	elapsed := time.Since(start)

	if got.Status != domain.StatusCompleted {
		t.Fatalf("status = %s (error %q), want completed", got.Status, got.Error)
	}
	if n := runs.Load(); n != 1 {
		t.Fatalf("activity body ran %d times, want 1 (injected failure happens before it)", n)
	}
	// The first failure must be released with backoff (>= 500ms base).
	if elapsed < 400*time.Millisecond {
		t.Fatalf("retry completed after %s, want backoff delay before success", elapsed)
	}
	events := chaosHistory(t, st, exec.ID)
	if n := countEventType(events, domain.EventActivityScheduled); n != 1 {
		t.Fatalf("ActivityScheduled events = %d, want 1", n)
	}
	if n := countEventType(events, domain.EventActivityFailed); n != 0 {
		t.Fatalf("ActivityFailed events = %d, want 0 for a retried success", n)
	}
	if n := countEventType(events, domain.EventActivityCompleted); n != 1 {
		t.Fatalf("ActivityCompleted events = %d, want 1", n)
	}
}

// TestChaosRetriesExhaustedFailsExecution proves that exceeding MaxAttempts
// records an activity failure, wakes the workflow, and ends the execution as
// failed with the underlying cause.
func TestChaosRetriesExhaustedFailsExecution(t *testing.T) {
	st := newTestStore(t)
	log := chaosLogger()
	reg := engine.NewRegistry()

	var runs atomic.Int32
	if err := reg.RegisterWorkflow("chaos.exhaust", 1, func(ctx *sdk.Context, _ json.RawMessage) (any, error) {
		return nil, ctx.Activity("chaos.never", nil).Get(nil)
	}); err != nil {
		t.Fatalf("register workflow: %v", err)
	}
	if err := reg.RegisterActivity("chaos.never", func(context.Context, sdk.ActivityInput) (any, error) {
		runs.Add(1)
		return "ok", nil
	}); err != nil {
		t.Fatalf("register activity: %v", err)
	}

	ctl := chaos.New()
	ctl.Set(chaos.Snapshot{FailActivities: 10})
	eng := engine.New(st, reg, log, engine.Config{MaxAttempts: 2, Chaos: ctl})
	startChaosPool(t, st, eng, log, 2, 300*time.Millisecond)

	exec, err := eng.Start(context.Background(), engine.StartRequest{Workflow: "chaos.exhaust", Version: 1})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	got := waitChaosTerminal(t, st, exec.ID, 10*time.Second)
	if got.Status != domain.StatusFailed {
		t.Fatalf("status = %s, want failed", got.Status)
	}
	if !strings.Contains(got.Error, chaos.ErrInjected.Error()) {
		t.Fatalf("execution error = %q, want it to contain %q", got.Error, chaos.ErrInjected.Error())
	}
	if n := runs.Load(); n != 0 {
		t.Fatalf("activity body ran %d times, want 0", n)
	}
	events := chaosHistory(t, st, exec.ID)
	if n := countEventType(events, domain.EventActivityFailed); n != 1 {
		t.Fatalf("ActivityFailed events = %d, want 1", n)
	}
	if n := countEventType(events, domain.EventWorkflowFailed); n != 1 {
		t.Fatalf("WorkflowFailed events = %d, want 1", n)
	}
	if n := countEventType(events, domain.EventActivityCompleted); n != 0 {
		t.Fatalf("ActivityCompleted events = %d, want 0", n)
	}
}

// TestChaosHeartbeatKeepsLeaseAlive runs an activity longer than its lease
// with concurrency 2. Heartbeats must renew the lease so the reaper never
// hands a second copy to the other activity loop.
func TestChaosHeartbeatKeepsLeaseAlive(t *testing.T) {
	st := newTestStore(t)
	log := chaosLogger()
	reg := engine.NewRegistry()

	var runs atomic.Int32
	if err := reg.RegisterWorkflow("chaos.heartbeat", 1, func(ctx *sdk.Context, _ json.RawMessage) (any, error) {
		return nil, ctx.Activity("chaos.slow", nil).Get(nil)
	}); err != nil {
		t.Fatalf("register workflow: %v", err)
	}
	if err := reg.RegisterActivity("chaos.slow", func(ctx context.Context, _ sdk.ActivityInput) (any, error) {
		runs.Add(1)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(800 * time.Millisecond):
		}
		return "slow-done", nil
	}); err != nil {
		t.Fatalf("register activity: %v", err)
	}

	eng := engine.New(st, reg, log, engine.Config{})
	startChaosPool(t, st, eng, log, 2, 350*time.Millisecond)

	exec, err := eng.Start(context.Background(), engine.StartRequest{Workflow: "chaos.heartbeat", Version: 1})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	got := waitChaosTerminal(t, st, exec.ID, 10*time.Second)
	if got.Status != domain.StatusCompleted {
		t.Fatalf("status = %s (error %q), want completed", got.Status, got.Error)
	}
	if n := runs.Load(); n != 1 {
		t.Fatalf("activity ran %d times, want 1 (lease heartbeat failed)", n)
	}
	events := chaosHistory(t, st, exec.ID)
	if n := countEventType(events, domain.EventActivityCompleted); n != 1 {
		t.Fatalf("ActivityCompleted events = %d, want 1", n)
	}
}

// TestChaosTimerFiresAfterDelay proves durable sleeps run as delayed tasks
// through the real Postgres queue and wake the workflow afterwards.
func TestChaosTimerFiresAfterDelay(t *testing.T) {
	st := newTestStore(t)
	log := chaosLogger()
	reg := engine.NewRegistry()

	if err := reg.RegisterWorkflow("chaos.timer", 1, func(ctx *sdk.Context, _ json.RawMessage) (any, error) {
		if err := ctx.Sleep(150 * time.Millisecond); err != nil {
			return nil, err
		}
		return "awake", nil
	}); err != nil {
		t.Fatalf("register workflow: %v", err)
	}

	eng := engine.New(st, reg, log, engine.Config{})
	startChaosPool(t, st, eng, log, 1, 300*time.Millisecond)

	start := time.Now()
	exec, err := eng.Start(context.Background(), engine.StartRequest{Workflow: "chaos.timer", Version: 1})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	got := waitChaosTerminal(t, st, exec.ID, 10*time.Second)
	elapsed := time.Since(start)

	if got.Status != domain.StatusCompleted {
		t.Fatalf("status = %s (error %q), want completed", got.Status, got.Error)
	}
	if elapsed < 100*time.Millisecond {
		t.Fatalf("sleeping workflow finished in %s, want at least ~150ms", elapsed)
	}
	events := chaosHistory(t, st, exec.ID)
	startedIdx, firedIdx, completedIdx := -1, -1, -1
	for i, e := range events {
		switch e.Type {
		case domain.EventTimerStarted:
			startedIdx = i
		case domain.EventTimerFired:
			firedIdx = i
		case domain.EventWorkflowCompleted:
			completedIdx = i
		}
	}
	if startedIdx < 0 || firedIdx < 0 || completedIdx < 0 {
		t.Fatalf("missing timer/completion events: %+v", events)
	}
	if !(startedIdx < firedIdx && firedIdx < completedIdx) {
		t.Fatalf("timer events out of order: started=%d fired=%d completed=%d", startedIdx, firedIdx, completedIdx)
	}
}

// TestChaosCancelCompensatesThroughRetry cancels a workflow waiting on a
// signal, injects a failure into its compensation activity, and proves the
// retry succeeds and the execution ends cancelled after the saga rollback.
func TestChaosCancelCompensatesThroughRetry(t *testing.T) {
	st := newTestStore(t)
	log := chaosLogger()
	reg := engine.NewRegistry()

	var bookRuns, releaseRuns atomic.Int32
	if err := reg.RegisterWorkflow("chaos.cancel", 1, func(ctx *sdk.Context, _ json.RawMessage) (result any, err error) {
		saga := sdk.NewSaga(ctx)
		defer func() { err = saga.Compensate(err) }()

		if err := ctx.Activity("chaos.book", nil).Get(nil); err != nil {
			return nil, err
		}
		saga.OnRollback(func() error {
			return ctx.Activity("chaos.release", nil).Get(nil)
		})
		if err := ctx.WaitForSignal("approval").Get(nil); err != nil {
			return nil, err
		}
		return "booked", nil
	}); err != nil {
		t.Fatalf("register workflow: %v", err)
	}
	if err := reg.RegisterActivity("chaos.book", func(context.Context, sdk.ActivityInput) (any, error) {
		bookRuns.Add(1)
		return "booked", nil
	}); err != nil {
		t.Fatalf("register book activity: %v", err)
	}
	if err := reg.RegisterActivity("chaos.release", func(context.Context, sdk.ActivityInput) (any, error) {
		releaseRuns.Add(1)
		return "released", nil
	}); err != nil {
		t.Fatalf("register release activity: %v", err)
	}

	ctl := chaos.New()
	eng := engine.New(st, reg, log, engine.Config{Chaos: ctl})
	startChaosPool(t, st, eng, log, 2, 400*time.Millisecond)

	ctx := context.Background()
	exec, err := eng.Start(ctx, engine.StartRequest{Workflow: "chaos.cancel", Version: 1})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	waitChaosExecution(t, st, exec.ID, 10*time.Second, "waiting for approval", func(e domain.Execution) bool {
		return e.Status == domain.StatusWaiting
	})

	// The next activity attempt is the compensation step.
	ctl.Set(chaos.Snapshot{FailActivities: 1})
	if err := eng.Cancel(ctx, exec.ID, "user requested"); err != nil {
		t.Fatalf("cancel: %v", err)
	}

	got := waitChaosTerminal(t, st, exec.ID, 10*time.Second)
	if got.Status != domain.StatusCancelled {
		t.Fatalf("status = %s (error %q), want cancelled", got.Status, got.Error)
	}
	if n := bookRuns.Load(); n != 1 {
		t.Fatalf("book activity ran %d times, want 1", n)
	}
	if n := releaseRuns.Load(); n != 1 {
		t.Fatalf("release activity body ran %d times, want 1 (one injected failure before it)", n)
	}

	events := chaosHistory(t, st, exec.ID)
	cancelReqIdx, scheduledIdx, completedIdx, cancelledIdx := -1, -1, -1, -1
	var scheduledAt, completedAt time.Time
	cancelledReason := ""
	for i, e := range events {
		switch e.Type {
		case domain.EventWorkflowCancelRequested:
			cancelReqIdx = i
		case domain.EventActivityScheduled:
			p, err := domain.DecodePayload[domain.ActivityScheduled](e)
			if err != nil {
				t.Fatalf("decode scheduled: %v", err)
			}
			if p.Name == "chaos.release" {
				scheduledIdx = i
				scheduledAt = e.CreatedAt
				if !p.Compensation {
					t.Fatal("release activity was not tagged as compensation")
				}
			}
		case domain.EventActivityCompleted:
			p, err := domain.DecodePayload[domain.ActivityCompleted](e)
			if err != nil {
				t.Fatalf("decode completed: %v", err)
			}
			if p.Name == "chaos.release" {
				completedIdx = i
				completedAt = e.CreatedAt
			}
		case domain.EventWorkflowCancelled:
			cancelledIdx = i
			p, err := domain.DecodePayload[domain.WorkflowCancelled](e)
			if err != nil {
				t.Fatalf("decode cancelled: %v", err)
			}
			cancelledReason = p.Reason
		}
	}
	if cancelReqIdx < 0 || scheduledIdx < 0 || completedIdx < 0 || cancelledIdx < 0 {
		t.Fatalf("missing cancellation events: cancelReq=%d scheduled=%d completed=%d cancelled=%d (history: %+v)",
			cancelReqIdx, scheduledIdx, completedIdx, cancelledIdx, events)
	}
	if !(cancelReqIdx < scheduledIdx && scheduledIdx < completedIdx && completedIdx < cancelledIdx) {
		t.Fatalf("unexpected cancellation event order: cancelReq=%d scheduled=%d completed=%d cancelled=%d",
			cancelReqIdx, scheduledIdx, completedIdx, cancelledIdx)
	}
	// A transient injected failure is not a fact: it never enters history.
	// The backoff before the successful retry is visible as the gap between
	// the compensation schedule and its completion.
	if delay := completedAt.Sub(scheduledAt); delay < 400*time.Millisecond {
		t.Fatalf("release completed %s after being scheduled, want retry backoff delay", delay)
	}
	if n := countEventType(events, domain.EventActivityFailed); n != 0 {
		t.Fatalf("ActivityFailed events = %d, want 0 (transient failure is retried, not recorded)", n)
	}
	if cancelledReason != "user requested" {
		t.Fatalf("cancelled reason = %q, want %q", cancelledReason, "user requested")
	}
	if n := countCompletedActivity(t, events, "chaos.release"); n != 1 {
		t.Fatalf("ActivityCompleted(chaos.release) = %d, want 1", n)
	}
	if n := countEventType(events, domain.EventWorkflowCancelled); n != 1 {
		t.Fatalf("WorkflowCancelled events = %d, want 1", n)
	}
	if n := countEventType(events, domain.EventWorkflowCompleted); n != 0 {
		t.Fatalf("WorkflowCompleted events = %d, want 0", n)
	}
}

// TestChaosCancelDoesNotDuplicateStreamingWorkflow is a small sanity check
// that cancel after completion is a no-op and leaves history untouched.
func TestChaosCancelAfterCompletionIsNoop(t *testing.T) {
	st := newTestStore(t)
	log := chaosLogger()
	reg := engine.NewRegistry()
	if err := reg.RegisterWorkflow("chaos.done", 1, func(*sdk.Context, json.RawMessage) (any, error) {
		return "done", nil
	}); err != nil {
		t.Fatalf("register workflow: %v", err)
	}
	eng := engine.New(st, reg, log, engine.Config{})
	startChaosPool(t, st, eng, log, 1, 300*time.Millisecond)
	ctx := context.Background()
	exec, err := eng.Start(ctx, engine.StartRequest{Workflow: "chaos.done", Version: 1})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	waitChaosTerminal(t, st, exec.ID, 10*time.Second)

	before := chaosHistory(t, st, exec.ID)
	if err := eng.Cancel(ctx, exec.ID, "late cancel"); err != nil {
		t.Fatalf("late cancel: %v", err)
	}
	after := chaosHistory(t, st, exec.ID)
	if len(after) != len(before) {
		t.Fatalf("late cancel appended %d events", len(after)-len(before))
	}
}
