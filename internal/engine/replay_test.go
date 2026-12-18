package engine

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/develoFavour/relay/sdk"
	"github.com/google/uuid"
)

var replayBase = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

func mustPayload(t *testing.T, v any) json.RawMessage {
	t.Helper()
	payload, err := domain.EncodePayload(v)
	if err != nil {
		t.Fatalf("encode payload: %v", err)
	}
	return payload
}

func replayFixture(t *testing.T) (domain.Execution, []domain.Event) {
	t.Helper()

	exec := domain.Execution{
		ID:        uuid.MustParse("11111111-1111-1111-1111-111111111111"),
		CreatedAt: replayBase,
	}
	history := []domain.Event{
		{
			ExecutionID: exec.ID, Seq: 1, Type: domain.EventExecutionStarted,
			Payload: mustPayload(t, domain.ExecutionStarted{
				Workflow: "wf", Version: 1, StartedAt: replayBase,
			}),
		},
		{
			ExecutionID: exec.ID, Seq: 2, Type: domain.EventActivityScheduled,
			Payload: mustPayload(t, domain.ActivityScheduled{Name: "first"}),
		},
		{
			ExecutionID: exec.ID, Seq: 3, Type: domain.EventActivityCompleted,
			Payload: mustPayload(t, domain.ActivityCompleted{
				Name: "first", Result: json.RawMessage(`{"n":1}`),
			}),
		},
	}
	return exec, history
}

func TestReplayIsDeterministic(t *testing.T) {
	t.Parallel()

	exec, history := replayFixture(t)
	workflow := func(ctx *sdk.Context, _ json.RawMessage) (any, error) {
		var first struct {
			N int `json:"n"`
		}
		if err := ctx.Activity("first", nil).Get(&first); err != nil {
			return nil, err
		}
		// The UUID and clock below must be identical across replays.
		return map[string]any{
			"n":    first.N,
			"uuid": ctx.UUID().String(),
			"now":  ctx.Now(),
		}, nil
	}

	run := func() []command {
		r, err := newReplay(exec, history)
		if err != nil {
			t.Fatalf("newReplay: %v", err)
		}
		return runWorkflow(workflow, r, nil)
	}

	first, second := run(), run()
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("replay differs between runs:\n first: %+v\nsecond: %+v", first, second)
	}

	// The clock must come from history, not the wall clock.
	r, err := newReplay(exec, history)
	if err != nil {
		t.Fatalf("newReplay: %v", err)
	}
	if got := r.Now(); !got.Equal(replayBase) {
		t.Fatalf("Now() = %v, want recorded %v", got, replayBase)
	}
}

func TestReplayBlocksOnNewActivity(t *testing.T) {
	t.Parallel()

	exec, history := replayFixture(t)
	workflow := func(ctx *sdk.Context, _ json.RawMessage) (any, error) {
		if err := ctx.Activity("first", nil).Get(nil); err != nil {
			return nil, err
		}
		if err := ctx.Activity("second", map[string]string{"x": "y"}).Get(nil); err != nil {
			return nil, err
		}
		return "done", nil
	}

	r, err := newReplay(exec, history)
	if err != nil {
		t.Fatalf("newReplay: %v", err)
	}
	cmds := runWorkflow(workflow, r, nil)
	if len(cmds) != 1 {
		t.Fatalf("got %d commands, want 1: %+v", len(cmds), cmds)
	}
	sched, ok := cmds[0].(scheduleActivity)
	if !ok {
		t.Fatalf("command = %T, want scheduleActivity", cmds[0])
	}
	if sched.name != "second" {
		t.Fatalf("scheduled %q, want second", sched.name)
	}
	if sched.idempotencyKey != idempotencyKey(exec.ID, 1, "second") {
		t.Fatalf("unexpected idempotency key %q", sched.idempotencyKey)
	}

	// The same decision replayed again must produce the same key.
	r2, err := newReplay(exec, history)
	if err != nil {
		t.Fatalf("newReplay: %v", err)
	}
	cmds2 := runWorkflow(workflow, r2, nil)
	if got := cmds2[0].(scheduleActivity).idempotencyKey; got != sched.idempotencyKey {
		t.Fatalf("idempotency key changed between replays: %q != %q", got, sched.idempotencyKey)
	}
}

func TestReplayDetectsNonDeterminism(t *testing.T) {
	t.Parallel()

	exec, history := replayFixture(t)
	workflow := func(ctx *sdk.Context, _ json.RawMessage) (any, error) {
		// History recorded "first", code now calls "renamed".
		if err := ctx.Activity("renamed", nil).Get(nil); err != nil {
			return nil, err
		}
		return "done", nil
	}

	r, err := newReplay(exec, history)
	if err != nil {
		t.Fatalf("newReplay: %v", err)
	}
	cmds := runWorkflow(workflow, r, nil)
	if len(cmds) != 1 {
		t.Fatalf("got %d commands, want 1", len(cmds))
	}
	fail, ok := cmds[0].(failWorkflow)
	if !ok {
		t.Fatalf("command = %T, want failWorkflow", cmds[0])
	}
	if !errors.Is(fail.err, ErrNonDeterministic) {
		t.Fatalf("error = %v, want ErrNonDeterministic", fail.err)
	}
}

func TestReplayTimersAndSignals(t *testing.T) {
	t.Parallel()

	exec := domain.Execution{
		ID:        uuid.MustParse("22222222-2222-2222-2222-222222222222"),
		CreatedAt: replayBase,
	}
	fireAt := replayBase.Add(time.Hour)
	history := []domain.Event{
		{
			ExecutionID: exec.ID, Seq: 1, Type: domain.EventExecutionStarted,
			Payload: mustPayload(t, domain.ExecutionStarted{Workflow: "wf", Version: 1, StartedAt: replayBase}),
		},
		{
			ExecutionID: exec.ID, Seq: 2, Type: domain.EventActivityScheduled,
			Payload: mustPayload(t, domain.ActivityScheduled{Name: "first"}),
		},
		{
			ExecutionID: exec.ID, Seq: 3, Type: domain.EventActivityCompleted,
			Payload: mustPayload(t, domain.ActivityCompleted{Name: "first", Result: json.RawMessage(`1`)}),
		},
		{
			ExecutionID: exec.ID, Seq: 4, Type: domain.EventTimerStarted,
			Payload: mustPayload(t, domain.TimerStarted{DurationNs: int64(time.Hour), FireAt: fireAt}),
		},
		{
			ExecutionID: exec.ID, Seq: 5, Type: domain.EventTimerFired,
			Payload: mustPayload(t, domain.TimerFired{FiredAt: fireAt}),
		},
		{
			ExecutionID: exec.ID, Seq: 6, Type: domain.EventSignalReceived,
			Payload: mustPayload(t, domain.SignalReceived{Name: "approval", Payload: json.RawMessage(`{"ok":true}`)}),
		},
	}

	workflow := func(ctx *sdk.Context, _ json.RawMessage) (any, error) {
		var n int
		if err := ctx.Activity("first", nil).Get(&n); err != nil {
			return nil, err
		}
		if err := ctx.Sleep(time.Hour); err != nil {
			return nil, err
		}
		var approval map[string]bool
		if err := ctx.WaitForSignal("approval").Get(&approval); err != nil {
			return nil, err
		}
		return map[string]any{"n": n, "ok": approval["ok"], "now": ctx.Now()}, nil
	}

	run := func(history []domain.Event) []command {
		r, err := newReplay(exec, history)
		if err != nil {
			t.Fatalf("newReplay: %v", err)
		}
		return runWorkflow(workflow, r, nil)
	}

	first, second := run(history), run(history)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("replay differs between runs:\n first: %+v\nsecond: %+v", first, second)
	}

	// The logical clock advanced to the recorded fire time.
	done, ok := first[0].(completeWorkflow)
	if !ok {
		t.Fatalf("command = %T, want completeWorkflow", first[0])
	}
	var out struct {
		Now time.Time `json:"now"`
	}
	if err := json.Unmarshal(done.result, &out); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	if !out.Now.Equal(fireAt) {
		t.Fatalf("logical now = %v, want %v", out.Now, fireAt)
	}

	// A started-but-unfired timer blocks without producing commands.
	r, err := newReplay(exec, history[:4])
	if err != nil {
		t.Fatalf("newReplay: %v", err)
	}
	if cmds := runWorkflow(workflow, r, nil); len(cmds) != 0 {
		t.Fatalf("pending timer produced commands: %+v", cmds)
	}
}

func TestReplayStopsAtSignalOnCancel(t *testing.T) {
	t.Parallel()

	exec := domain.Execution{
		ID:        uuid.MustParse("33333333-3333-3333-3333-333333333333"),
		CreatedAt: replayBase,
	}
	history := []domain.Event{
		{
			ExecutionID: exec.ID, Seq: 1, Type: domain.EventExecutionStarted,
			Payload: mustPayload(t, domain.ExecutionStarted{Workflow: "wf", Version: 1, StartedAt: replayBase}),
		},
		{
			ExecutionID: exec.ID, Seq: 2, Type: domain.EventWorkflowCancelRequested,
			Payload: mustPayload(t, domain.WorkflowCancelRequested{Reason: "test"}),
		},
	}

	workflow := func(ctx *sdk.Context, _ json.RawMessage) (result any, err error) {
		saga := sdk.NewSaga(ctx)
		defer func() { err = saga.Compensate(err) }()
		saga.OnRollback(func() error { return ctx.Activity("undo", nil).Get(nil) })

		if !ctx.Cancelled() {
			return nil, errors.New("workflow did not observe the cancellation")
		}
		var approval map[string]bool
		if err := ctx.WaitForSignal("approval").Get(&approval); err != nil {
			return nil, err
		}
		return approval, nil
	}

	r, err := newReplay(exec, history)
	if err != nil {
		t.Fatalf("newReplay: %v", err)
	}
	cmds := runWorkflow(workflow, r, nil)
	if len(cmds) != 1 {
		t.Fatalf("commands = %+v, want one compensation schedule", cmds)
	}
	sched, ok := cmds[0].(scheduleActivity)
	if !ok || sched.name != "undo" || !sched.compensation {
		t.Fatalf("unexpected command %+v", cmds[0])
	}
}

func TestReplayDetectsUnconsumedTimer(t *testing.T) {
	t.Parallel()

	exec := domain.Execution{
		ID:        uuid.MustParse("44444444-4444-4444-4444-444444444444"),
		CreatedAt: replayBase,
	}
	fireAt := replayBase.Add(time.Hour)
	history := []domain.Event{
		{
			ExecutionID: exec.ID, Seq: 1, Type: domain.EventExecutionStarted,
			Payload: mustPayload(t, domain.ExecutionStarted{Workflow: "wf", Version: 1, StartedAt: replayBase}),
		},
		{
			ExecutionID: exec.ID, Seq: 2, Type: domain.EventTimerStarted,
			Payload: mustPayload(t, domain.TimerStarted{DurationNs: int64(time.Hour), FireAt: fireAt}),
		},
		{
			ExecutionID: exec.ID, Seq: 3, Type: domain.EventTimerFired,
			Payload: mustPayload(t, domain.TimerFired{FiredAt: fireAt}),
		},
	}
	// The code no longer sleeps even though history recorded a timer.
	workflow := func(*sdk.Context, json.RawMessage) (any, error) { return "done", nil }

	r, err := newReplay(exec, history)
	if err != nil {
		t.Fatalf("newReplay: %v", err)
	}
	cmds := runWorkflow(workflow, r, nil)
	if len(cmds) != 1 {
		t.Fatalf("got %d commands, want 1", len(cmds))
	}
	fail, ok := cmds[0].(failWorkflow)
	if !ok {
		t.Fatalf("command = %T, want failWorkflow", cmds[0])
	}
	if !errors.Is(fail.err, ErrNonDeterministic) {
		t.Fatalf("error = %v, want ErrNonDeterministic", fail.err)
	}
}

func TestReplayRejectsCorruptHistory(t *testing.T) {
	t.Parallel()

	exec, history := replayFixture(t)
	// Completion without a matching schedule is corruption.
	history = append(history, domain.Event{
		Seq:  4,
		Type: domain.EventActivityCompleted,
		Payload: mustPayload(t, domain.ActivityCompleted{
			Name: "ghost", Result: json.RawMessage(`null`),
		}),
	})
	if _, err := newReplay(exec, history); !errors.Is(err, domain.ErrCorruptHistory) {
		t.Fatalf("error = %v, want ErrCorruptHistory", err)
	}
}
