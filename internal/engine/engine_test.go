package engine_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/develoFavour/relay/internal/engine"
	"github.com/develoFavour/relay/internal/store/memory"
	"github.com/develoFavour/relay/sdk"
)

const (
	testWorkflowName = "test-workflow"
	testActivityName = "test.greet"
)

type testRequest struct {
	Name string `json:"name"`
}

type testGreeting struct {
	Message string `json:"message"`
}

// testWorkflow is a minimal workflow local to these tests, so the engine
// package is tested independently from the examples.
func testWorkflow(ctx *sdk.Context, input json.RawMessage) (any, error) {
	var req testRequest
	if len(input) > 0 {
		if err := json.Unmarshal(input, &req); err != nil {
			return nil, err
		}
	}
	var out testGreeting
	if err := ctx.Activity(testActivityName, req).Get(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func testGreet(_ context.Context, in sdk.ActivityInput) (any, error) {
	var req testRequest
	if err := json.Unmarshal(in.Payload, &req); err != nil {
		return nil, err
	}
	return testGreeting{Message: "Hello, " + req.Name + "!"}, nil
}

func newTestEngine(t *testing.T) (*engine.Engine, *memory.Store) {
	t.Helper()
	return newTestEngineWith(t, func(reg *engine.Registry) {
		if err := reg.RegisterWorkflow(testWorkflowName, 1, testWorkflow); err != nil {
			t.Fatalf("register workflow: %v", err)
		}
		if err := reg.RegisterActivity(testActivityName, testGreet); err != nil {
			t.Fatalf("register activity: %v", err)
		}
	})
}

// newTestEngineWith lets each test register its own workflows and
// activities, and optionally tune the engine config.
func newTestEngineWith(t *testing.T, register func(*engine.Registry), tune ...func(*engine.Config)) (*engine.Engine, *memory.Store) {
	t.Helper()

	st := memory.New()
	reg := engine.NewRegistry()
	register(reg)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := engine.Config{
		Clock: func() time.Time { return time.Unix(0, 0).UTC() },
	}
	for _, fn := range tune {
		fn(&cfg)
	}
	eng := engine.New(st, reg, log, cfg)
	return eng, st
}

// drainTasks processes every ready task once, mirroring the worker loop
// without its timing: workflow and activity tasks until the queue is empty.
func drainTasks(t *testing.T, eng *engine.Engine, st *memory.Store) {
	t.Helper()
	ctx := context.Background()
	for range 20 {
		task, err := st.ClaimTask(ctx, domain.TaskWorkflow, "test", time.Minute)
		if err != nil {
			t.Fatalf("claim workflow task: %v", err)
		}
		if task != nil {
			if err := eng.ProcessWorkflowTask(ctx, *task); err != nil {
				t.Fatalf("process workflow task: %v", err)
			}
			if err := st.CompleteTask(ctx, task.ID); err != nil {
				t.Fatalf("complete task: %v", err)
			}
			continue
		}

		task, err = st.ClaimTask(ctx, domain.TaskActivity, "test", time.Minute)
		if err != nil {
			t.Fatalf("claim activity task: %v", err)
		}
		if task != nil {
			if err := eng.ProcessActivityTask(ctx, *task); err != nil {
				t.Fatalf("process activity task: %v", err)
			}
			if err := st.CompleteTask(ctx, task.ID); err != nil {
				t.Fatalf("complete task: %v", err)
			}
			continue
		}
		return // queue empty
	}
	t.Fatal("task queue did not drain")
}

func TestWorkflowRunsEndToEnd(t *testing.T) {
	t.Parallel()

	eng, st := newTestEngine(t)
	ctx := context.Background()

	exec, err := eng.Start(ctx, engine.StartRequest{
		Workflow: testWorkflowName,
		Version:  1,
		Input:    json.RawMessage(`{"name":"relay"}`),
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	drainTasks(t, eng, st)

	got, err := st.GetExecution(ctx, exec.ID)
	if err != nil {
		t.Fatalf("get execution: %v", err)
	}
	if got.Status != domain.StatusCompleted {
		t.Fatalf("status = %s, want completed (error: %s)", got.Status, got.Error)
	}

	var greeting testGreeting
	if err := json.Unmarshal(got.Output, &greeting); err != nil {
		t.Fatalf("decode output: %v", err)
	}
	if greeting.Message != "Hello, relay!" {
		t.Fatalf("unexpected greeting: %q", greeting.Message)
	}

	events, err := st.LoadEvents(ctx, exec.ID)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	want := []domain.EventType{
		domain.EventExecutionStarted,
		domain.EventActivityScheduled,
		domain.EventActivityCompleted,
		domain.EventWorkflowCompleted,
	}
	if len(events) != len(want) {
		t.Fatalf("got %d events, want %d", len(events), len(want))
	}
	for i, typ := range want {
		if events[i].Type != typ {
			t.Errorf("event %d = %s, want %s", i+1, events[i].Type, typ)
		}
		if events[i].Seq != int64(i+1) {
			t.Errorf("event %d has seq %d, want %d", i, events[i].Seq, i+1)
		}
	}
}

func TestDuplicateActivityResultIsRecordedOnce(t *testing.T) {
	t.Parallel()

	eng, st := newTestEngine(t)
	ctx := context.Background()
	exec, err := eng.Start(ctx, engine.StartRequest{
		Workflow: testWorkflowName, Version: 1, Input: json.RawMessage(`{"name":"relay"}`),
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	// The first workflow task schedules the activity.
	wfTask, err := st.ClaimTask(ctx, domain.TaskWorkflow, "test", time.Minute)
	if err != nil || wfTask == nil {
		t.Fatalf("claim workflow task: %v, %v", wfTask, err)
	}
	if err := eng.ProcessWorkflowTask(ctx, *wfTask); err != nil {
		t.Fatalf("process workflow task: %v", err)
	}
	if err := st.CompleteTask(ctx, wfTask.ID); err != nil {
		t.Fatalf("complete task: %v", err)
	}

	// Process the same activity task twice, as two workers could after a
	// lease expiry. The outcome must land in the log exactly once.
	actTask, err := st.ClaimTask(ctx, domain.TaskActivity, "test", time.Minute)
	if err != nil || actTask == nil {
		t.Fatalf("claim activity task: %v, %v", actTask, err)
	}
	for i := range 2 {
		if err := eng.ProcessActivityTask(ctx, *actTask); err != nil {
			t.Fatalf("activity attempt %d: %v", i+1, err)
		}
	}

	events, err := st.LoadEvents(ctx, exec.ID)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	var completions int
	for _, ev := range events {
		if ev.Type == domain.EventActivityCompleted {
			completions++
		}
	}
	if completions != 1 {
		t.Fatalf("recorded %d activity completions, want 1", completions)
	}
}

func TestCancelFinalizesAfterWorkflowUnwinds(t *testing.T) {
	t.Parallel()

	eng, st := newTestEngine(t)
	ctx := context.Background()
	exec, err := eng.Start(ctx, engine.StartRequest{
		Workflow: testWorkflowName, Version: 1, Input: json.RawMessage(`{"name":"relay"}`),
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	// Schedule the activity so there is in-flight work to cancel.
	wfTask, err := st.ClaimTask(ctx, domain.TaskWorkflow, "test", time.Minute)
	if err != nil || wfTask == nil {
		t.Fatalf("claim workflow task: %v, %v", wfTask, err)
	}
	if err := eng.ProcessWorkflowTask(ctx, *wfTask); err != nil {
		t.Fatalf("process workflow task: %v", err)
	}
	if err := st.CompleteTask(ctx, wfTask.ID); err != nil {
		t.Fatalf("complete task: %v", err)
	}
	actTask, err := st.ClaimTask(ctx, domain.TaskActivity, "test", time.Minute)
	if err != nil || actTask == nil {
		t.Fatalf("claim activity task: %v, %v", actTask, err)
	}

	if err := eng.Cancel(ctx, exec.ID, "user asked"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	got, err := st.GetExecution(ctx, exec.ID)
	if err != nil {
		t.Fatalf("get execution: %v", err)
	}
	if got.Status != domain.StatusCancelling {
		t.Fatalf("status after cancel request = %s, want cancelling", got.Status)
	}

	// An in-flight outcome is still recorded: it is a fact that happened.
	if err := eng.ProcessActivityTask(ctx, *actTask); err != nil {
		t.Fatalf("process activity after cancel: %v", err)
	}
	// The workflow's completion is then finalized as cancelled.
	drainTasks(t, eng, st)

	got, err = st.GetExecution(ctx, exec.ID)
	if err != nil {
		t.Fatalf("get execution: %v", err)
	}
	if got.Status != domain.StatusCancelled {
		t.Fatalf("final status = %s, want cancelled", got.Status)
	}

	events, err := st.LoadEvents(ctx, exec.ID)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	var cancelled, completed int
	for _, ev := range events {
		switch ev.Type {
		case domain.EventWorkflowCancelled:
			cancelled++
		case domain.EventWorkflowCompleted:
			completed++
		}
	}
	if cancelled != 1 || completed != 0 {
		t.Fatalf("got %d cancelled and %d completed events, want 1 and 0", cancelled, completed)
	}

	// Cancelling again is a no-op.
	if err := eng.Cancel(ctx, exec.ID, "again"); err != nil {
		t.Fatalf("second cancel: %v", err)
	}
}

func TestCancelRunsSagaCompensation(t *testing.T) {
	t.Parallel()

	noop := func(context.Context, sdk.ActivityInput) (any, error) { return nil, nil }
	eng, st := newTestEngineWith(t, func(reg *engine.Registry) {
		for _, name := range []string{"forward", "undo"} {
			if err := reg.RegisterActivity(name, noop); err != nil {
				t.Fatalf("register activity %s: %v", name, err)
			}
		}
		if err := reg.RegisterWorkflow("cancellable", 1, func(ctx *sdk.Context, _ json.RawMessage) (result any, err error) {
			saga := sdk.NewSaga(ctx)
			defer func() { err = saga.Compensate(err) }()

			if err = ctx.Activity("forward", nil).Get(nil); err != nil {
				return nil, err
			}
			saga.OnRollback(func() error { return ctx.Activity("undo", nil).Get(nil) })

			var approval map[string]bool
			if err = ctx.WaitForSignal("approval").Get(&approval); err != nil {
				return nil, err
			}
			return approval, nil
		}); err != nil {
			t.Fatalf("register workflow: %v", err)
		}
	})

	ctx := context.Background()
	exec, err := eng.Start(ctx, engine.StartRequest{Workflow: "cancellable", Version: 1})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	drainTasks(t, eng, st) // runs forward, then waits for approval

	if err := eng.Cancel(ctx, exec.ID, "changed my mind"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	drainTasks(t, eng, st) // signal wait returns ErrCancelled → undo runs → finalized

	got, err := st.GetExecution(ctx, exec.ID)
	if err != nil {
		t.Fatalf("get execution: %v", err)
	}
	if got.Status != domain.StatusCancelled {
		t.Fatalf("final status = %s, want cancelled", got.Status)
	}

	events, err := st.LoadEvents(ctx, exec.ID)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	var undo bool
	for _, ev := range events {
		if ev.Type == domain.EventWorkflowFailed {
			t.Fatal("cancelled workflow recorded a failure")
		}
		if ev.Type != domain.EventActivityScheduled {
			continue
		}
		p, err := domain.DecodePayload[domain.ActivityScheduled](ev)
		if err != nil {
			t.Fatalf("decode event: %v", err)
		}
		if p.Name == "undo" && p.Compensation {
			undo = true
		}
	}
	if !undo {
		t.Fatal("compensation activity was not scheduled on cancellation")
	}
}

func TestSignalResumesWorkflow(t *testing.T) {
	t.Parallel()

	eng, st := newTestEngineWith(t, func(reg *engine.Registry) {
		if err := reg.RegisterWorkflow("waiter", 1, func(ctx *sdk.Context, _ json.RawMessage) (any, error) {
			var approval map[string]bool
			if err := ctx.WaitForSignal("approval").Get(&approval); err != nil {
				return nil, err
			}
			return approval, nil
		}); err != nil {
			t.Fatalf("register workflow: %v", err)
		}
	})
	ctx := context.Background()
	exec, err := eng.Start(ctx, engine.StartRequest{Workflow: "waiter", Version: 1})
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	// The first replay blocks on the signal and records nothing.
	drainTasks(t, eng, st)
	got, err := st.GetExecution(ctx, exec.ID)
	if err != nil {
		t.Fatalf("get execution: %v", err)
	}
	if got.Status == domain.StatusCompleted {
		t.Fatal("workflow completed without a signal")
	}

	if err := eng.Signal(ctx, exec.ID, "approval", json.RawMessage(`{"approved":true}`)); err != nil {
		t.Fatalf("signal: %v", err)
	}
	drainTasks(t, eng, st)

	got, err = st.GetExecution(ctx, exec.ID)
	if err != nil {
		t.Fatalf("get execution: %v", err)
	}
	if got.Status != domain.StatusCompleted {
		t.Fatalf("status = %s, want completed (error: %s)", got.Status, got.Error)
	}
	if string(got.Output) != `{"approved":true}` {
		t.Fatalf("output = %s", got.Output)
	}
}

func TestSagaCompensatesInReverse(t *testing.T) {
	t.Parallel()

	noop := func(context.Context, sdk.ActivityInput) (any, error) { return nil, nil }
	eng, st := newTestEngineWith(t, func(reg *engine.Registry) {
		for _, name := range []string{"forward-a", "forward-b", "undo-a", "undo-b"} {
			if err := reg.RegisterActivity(name, noop); err != nil {
				t.Fatalf("register activity %s: %v", name, err)
			}
		}
		if err := reg.RegisterWorkflow("saga", 1, func(ctx *sdk.Context, _ json.RawMessage) (result any, err error) {
			saga := sdk.NewSaga(ctx)
			defer func() { err = saga.Compensate(err) }()

			if err = ctx.Activity("forward-a", nil).Get(nil); err != nil {
				return nil, err
			}
			saga.OnRollback(func() error { return ctx.Activity("undo-a", nil).Get(nil) })

			if err = ctx.Activity("forward-b", nil).Get(nil); err != nil {
				return nil, err
			}
			saga.OnRollback(func() error { return ctx.Activity("undo-b", nil).Get(nil) })

			return nil, errors.New("boom")
		}); err != nil {
			t.Fatalf("register workflow: %v", err)
		}
	})

	ctx := context.Background()
	exec, err := eng.Start(ctx, engine.StartRequest{Workflow: "saga", Version: 1})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	drainTasks(t, eng, st)

	got, err := st.GetExecution(ctx, exec.ID)
	if err != nil {
		t.Fatalf("get execution: %v", err)
	}
	if got.Status != domain.StatusFailed {
		t.Fatalf("status = %s, want failed", got.Status)
	}

	events, err := st.LoadEvents(ctx, exec.ID)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	var scheduled []string
	compensation := map[string]bool{}
	for _, ev := range events {
		if ev.Type != domain.EventActivityScheduled {
			continue
		}
		p, err := domain.DecodePayload[domain.ActivityScheduled](ev)
		if err != nil {
			t.Fatalf("decode event: %v", err)
		}
		scheduled = append(scheduled, p.Name)
		compensation[p.Name] = p.Compensation
	}
	if want := []string{"forward-a", "forward-b", "undo-b", "undo-a"}; !slices.Equal(scheduled, want) {
		t.Fatalf("activity order = %v, want %v", scheduled, want)
	}
	if compensation["forward-a"] || compensation["forward-b"] {
		t.Fatal("forward steps must not be tagged as compensation")
	}
	if !compensation["undo-a"] || !compensation["undo-b"] {
		t.Fatal("undo steps must be tagged as compensation")
	}
}

func TestSignalDoesNotOverwriteWaitingStatus(t *testing.T) {
	t.Parallel()

	eng, st := newTestEngineWith(t, func(reg *engine.Registry) {
		if err := reg.RegisterWorkflow("waiter", 1, func(ctx *sdk.Context, _ json.RawMessage) (any, error) {
			var approval map[string]bool
			if err := ctx.WaitForSignal("approval").Get(&approval); err != nil {
				return nil, err
			}
			return approval, nil
		}); err != nil {
			t.Fatalf("register workflow: %v", err)
		}
	})
	ctx := context.Background()
	exec, err := eng.Start(ctx, engine.StartRequest{Workflow: "waiter", Version: 1})
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	drainTasks(t, eng, st)
	got, err := st.GetExecution(ctx, exec.ID)
	if err != nil {
		t.Fatalf("get execution: %v", err)
	}
	if got.Status != domain.StatusWaiting {
		t.Fatalf("status after blocking on a signal = %s, want waiting", got.Status)
	}

	// Delivering the signal must not flip the projection: replay owns it.
	if err := eng.Signal(ctx, exec.ID, "approval", json.RawMessage(`{"approved":true}`)); err != nil {
		t.Fatalf("signal: %v", err)
	}
	got, err = st.GetExecution(ctx, exec.ID)
	if err != nil {
		t.Fatalf("get execution: %v", err)
	}
	if got.Status != domain.StatusWaiting {
		t.Fatalf("status right after signal = %s, want waiting until replay runs", got.Status)
	}

	drainTasks(t, eng, st)
	got, err = st.GetExecution(ctx, exec.ID)
	if err != nil {
		t.Fatalf("get execution: %v", err)
	}
	if got.Status != domain.StatusCompleted {
		t.Fatalf("final status = %s, want completed", got.Status)
	}
}

// failingChaos fails the next n activity attempts.
type failingChaos struct{ fails int }

func (c *failingChaos) BeforeActivity(context.Context) error {
	if c.fails > 0 {
		c.fails--
		return errors.New("injected failure")
	}
	return nil
}

func TestActivityRetriesAfterInjectedFailure(t *testing.T) {
	t.Parallel()

	var runs int
	gate := &failingChaos{fails: 1}
	eng, st := newTestEngineWith(t, func(reg *engine.Registry) {
		if err := reg.RegisterActivity("flaky", func(context.Context, sdk.ActivityInput) (any, error) {
			runs++
			return "ok", nil
		}); err != nil {
			t.Fatalf("register activity: %v", err)
		}
		if err := reg.RegisterWorkflow("flaky-workflow", 1, func(ctx *sdk.Context, _ json.RawMessage) (any, error) {
			var out string
			if err := ctx.Activity("flaky", nil).Get(&out); err != nil {
				return nil, err
			}
			return out, nil
		}); err != nil {
			t.Fatalf("register workflow: %v", err)
		}
	}, func(c *engine.Config) { c.Chaos = gate })

	ctx := context.Background()
	exec, err := eng.Start(ctx, engine.StartRequest{Workflow: "flaky-workflow", Version: 1})
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	wfTask, err := st.ClaimTask(ctx, domain.TaskWorkflow, "test", time.Minute)
	if err != nil || wfTask == nil {
		t.Fatalf("claim workflow task: %v, %v", wfTask, err)
	}
	if err := eng.ProcessWorkflowTask(ctx, *wfTask); err != nil {
		t.Fatalf("process workflow task: %v", err)
	}
	if err := st.CompleteTask(ctx, wfTask.ID); err != nil {
		t.Fatalf("complete task: %v", err)
	}

	actTask, err := st.ClaimTask(ctx, domain.TaskActivity, "test", time.Minute)
	if err != nil || actTask == nil {
		t.Fatalf("claim activity task: %v, %v", actTask, err)
	}
	if err := eng.ProcessActivityTask(ctx, *actTask); err == nil {
		t.Fatal("expected the injected failure to surface")
	}
	if runs != 0 {
		t.Fatalf("activity ran %d times despite the injected failure", runs)
	}

	// The worker would release and retry the task.
	if err := st.ReleaseTask(ctx, actTask.ID, 0, false); err != nil {
		t.Fatalf("release task: %v", err)
	}
	actTask, err = st.ClaimTask(ctx, domain.TaskActivity, "test", time.Minute)
	if err != nil || actTask == nil {
		t.Fatalf("re-claim activity task: %v, %v", actTask, err)
	}
	if err := eng.ProcessActivityTask(ctx, *actTask); err != nil {
		t.Fatalf("retry activity: %v", err)
	}
	if runs != 1 {
		t.Fatalf("activity ran %d times, want 1 successful run", runs)
	}

	drainTasks(t, eng, st)
	got, err := st.GetExecution(ctx, exec.ID)
	if err != nil {
		t.Fatalf("get execution: %v", err)
	}
	if got.Status != domain.StatusCompleted {
		t.Fatalf("final status = %s, want completed", got.Status)
	}
}

func TestStartValidatesRequest(t *testing.T) {
	t.Parallel()

	eng, _ := newTestEngine(t)
	ctx := context.Background()

	tests := []struct {
		name string
		req  engine.StartRequest
	}{
		{"missing workflow", engine.StartRequest{Version: 1}},
		{"bad version", engine.StartRequest{Workflow: testWorkflowName}},
		{"unregistered workflow", engine.StartRequest{Workflow: "nope", Version: 1}},
		{"invalid input", engine.StartRequest{Workflow: testWorkflowName, Version: 1, Input: json.RawMessage(`{`)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := eng.Start(ctx, tt.req); err == nil {
				t.Fatal("expected an error")
			} else if !errors.Is(err, domain.ErrInvalid) {
				t.Fatalf("error = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestFailExecutionDuringCancellationFinalizesCancelled(t *testing.T) {
	t.Parallel()

	eng, st := newTestEngine(t)
	ctx := context.Background()

	exec, err := eng.Start(ctx, engine.StartRequest{Workflow: testWorkflowName, Version: 1})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := eng.Cancel(ctx, exec.ID, "user withdrew"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	// Simulate a workflow/timer task exhausting its retries after the
	// cancel request moved the projection to cancelling.
	cause := errors.New("workflow task exhausted")
	if err := eng.FailExecution(ctx, exec.ID, cause); err != nil {
		t.Fatalf("fail execution: %v", err)
	}

	got, err := st.GetExecution(ctx, exec.ID)
	if err != nil {
		t.Fatalf("get execution: %v", err)
	}
	if got.Status != domain.StatusCancelled {
		t.Fatalf("status = %s, want cancelled", got.Status)
	}
	if got.Error != cause.Error() {
		t.Fatalf("error = %q, want %q", got.Error, cause.Error())
	}

	events, err := st.LoadEvents(ctx, exec.ID)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	var cancelledPayload domain.WorkflowCancelled
	var cancelled, failed int
	for _, ev := range events {
		switch ev.Type {
		case domain.EventWorkflowCancelled:
			cancelled++
			if err := json.Unmarshal(ev.Payload, &cancelledPayload); err != nil {
				t.Fatalf("decode cancelled payload: %v", err)
			}
		case domain.EventWorkflowFailed:
			failed++
		}
	}
	if cancelled != 1 || failed != 0 {
		t.Fatalf("terminal events: cancelled=%d failed=%d, want 1 and 0", cancelled, failed)
	}
	if cancelledPayload.Reason != "user withdrew" {
		t.Fatalf("cancelled reason = %q, want %q", cancelledPayload.Reason, "user withdrew")
	}
	if cancelledPayload.Error != cause.Error() {
		t.Fatalf("cancelled error = %q, want %q", cancelledPayload.Error, cause.Error())
	}
}
