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
