package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/develoFavour/relay/sdk"
	"github.com/google/uuid"
)

// propOp is one deterministic step in a generated workflow. The same plan
// drives both the history builder and the workflow implementation, so a
// completed replay must always reproduce the plan exactly.
type propOp struct {
	kind string // activity, sleep, uuid, rand, now
	name string
	dur  time.Duration
}

var propNames = []string{"alpha", "beta", "gamma"}

// randomPlan returns a plan with at least one activity and at least one
// timer, so every divergence mutation has something to diverge from.
func randomPlan(rng *rand.Rand) []propOp {
	ops := []propOp{
		{kind: "activity", name: propNames[rng.Intn(len(propNames))]},
		{kind: "sleep", dur: time.Duration(rng.Intn(3)+1) * time.Minute},
	}
	for range rng.Intn(6) {
		switch rng.Intn(10) {
		case 0, 1, 2, 3:
			ops = append(ops, propOp{kind: "activity", name: propNames[rng.Intn(len(propNames))]})
		case 4, 5:
			ops = append(ops, propOp{kind: "sleep", dur: time.Duration(rng.Intn(5)+1) * time.Minute})
		case 6:
			ops = append(ops, propOp{kind: "uuid"})
		case 7:
			ops = append(ops, propOp{kind: "rand"})
		case 8:
			ops = append(ops, propOp{kind: "now"})
		case 9:
			ops = append(ops, propOp{kind: "activity", name: propNames[rng.Intn(len(propNames))]})
		}
	}
	return ops
}

func planWorkflow(ops []propOp) sdk.WorkflowFunc {
	return func(ctx *sdk.Context, _ json.RawMessage) (any, error) {
		observations := make([]string, 0, len(ops))
		for _, op := range ops {
			switch op.kind {
			case "activity":
				var out struct {
					Op int `json:"op"`
				}
				if err := ctx.Activity(op.name, nil).Get(&out); err != nil {
					return nil, err
				}
				observations = append(observations, fmt.Sprintf("%s:%d", op.name, out.Op))
			case "sleep":
				if err := ctx.Sleep(op.dur); err != nil {
					return nil, err
				}
				observations = append(observations, "slept:"+ctx.Now().Format(time.RFC3339Nano))
			case "uuid":
				observations = append(observations, "uuid:"+ctx.UUID().String())
			case "rand":
				observations = append(observations, fmt.Sprintf("rand:%d", ctx.Rand().Int63()))
			case "now":
				observations = append(observations, "now:"+ctx.Now().Format(time.RFC3339Nano))
			default:
				panic("unknown op " + op.kind)
			}
		}
		return observations, nil
	}
}

// planHistory records the events a successful run of plan would leave.
func planHistory(t *testing.T, execID uuid.UUID, startedAt time.Time, ops []propOp) []domain.Event {
	t.Helper()

	seq := 0
	fireAt := startedAt
	events := make([]domain.Event, 0, 1+2*len(ops))
	add := func(typ domain.EventType, payload json.RawMessage) {
		seq++
		events = append(events, domain.Event{
			ExecutionID: execID, Seq: int64(seq), Type: typ, Payload: payload, CreatedAt: startedAt,
		})
	}

	add(domain.EventExecutionStarted, mustPayload(t, domain.ExecutionStarted{
		Workflow: "prop", Version: 1, StartedAt: startedAt,
	}))
	activityIdx := 0
	for i, op := range ops {
		switch op.kind {
		case "activity":
			result, err := json.Marshal(map[string]int{"op": i})
			if err != nil {
				t.Fatalf("encode activity result: %v", err)
			}
			add(domain.EventActivityScheduled, mustPayload(t, domain.ActivityScheduled{
				Name: op.name, IdempotencyKey: idempotencyKey(execID, activityIdx, op.name),
			}))
			add(domain.EventActivityCompleted, mustPayload(t, domain.ActivityCompleted{
				Name: op.name, Result: result,
			}))
			activityIdx++
		case "sleep":
			fireAt = fireAt.Add(op.dur)
			add(domain.EventTimerStarted, mustPayload(t, domain.TimerStarted{
				DurationNs: int64(op.dur), FireAt: fireAt,
			}))
			add(domain.EventTimerFired, mustPayload(t, domain.TimerFired{FiredAt: fireAt}))
		}
	}
	return events
}

func propExecution(seed int) domain.Execution {
	id := uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("replay-property-%d", seed)))
	return domain.Execution{ID: id, CreatedAt: replayBase}
}

func replayPlan(t *testing.T, exec domain.Execution, history []domain.Event, ops []propOp) []command {
	t.Helper()
	r, err := newReplay(exec, history)
	if err != nil {
		t.Fatalf("newReplay: %v", err)
	}
	return runWorkflow(planWorkflow(ops), r, nil)
}

// TestReplayDeterminismProperty runs generated plans through the replay twice
// and requires byte-identical results. It also checks that every generated
// activity index/name maps to a stable, unique idempotency key.
func TestReplayDeterminismProperty(t *testing.T) {
	t.Parallel()

	for seed := range 120 {
		rng := rand.New(rand.NewSource(int64(seed) + 1))
		ops := randomPlan(rng)
		exec := propExecution(seed)
		history := planHistory(t, exec.ID, replayBase, ops)

		first := replayPlan(t, exec, history, ops)
		second := replayPlan(t, exec, history, ops)
		if !reflect.DeepEqual(first, second) {
			t.Fatalf("seed %d: replay differs between runs:\n first: %+v\nsecond: %+v", seed, first, second)
		}
		if len(first) != 1 {
			t.Fatalf("seed %d: got %d commands, want one completion", seed, len(first))
		}
		done, ok := first[0].(completeWorkflow)
		if !ok {
			t.Fatalf("seed %d: command = %T, want completeWorkflow", seed, first[0])
		}

		var observations []string
		if err := json.Unmarshal(done.result, &observations); err != nil {
			t.Fatalf("seed %d: decode result: %v", seed, err)
		}
		if len(observations) != len(ops) {
			t.Fatalf("seed %d: %d observations, want %d", seed, len(observations), len(ops))
		}

		// Every activity call's deterministic key must match its position.
		activityIdx := 0
		for i, op := range ops {
			if op.kind != "activity" {
				continue
			}
			want := idempotencyKey(exec.ID, activityIdx, op.name)
			// The observation embeds the result op index, not the key, so
			// verify the key function independently against its contract.
			h := sha256.New()
			h.Write(exec.ID[:])
			fmt.Fprintf(h, ":%d:%s", activityIdx, op.name)
			if got := hex.EncodeToString(h.Sum(nil)); got != want {
				t.Fatalf("seed %d: key for activity %d (%q) = %q, want %q", seed, i, op.name, want, got)
			}
			activityIdx++
		}
	}
}

// TestReplayDivergenceProperty mutates one recorded decision at a time and
// requires replay to report non-determinism instead of silently completing
// against a history that no longer matches the code.
func TestReplayDivergenceProperty(t *testing.T) {
	t.Parallel()

	for seed := range 80 {
		rng := rand.New(rand.NewSource(int64(seed) + 101))
		ops := randomPlan(rng)
		exec := propExecution(seed + 1000)
		history := planHistory(t, exec.ID, replayBase, ops)

		// 0: rename the first activity in code.
		renamed := append([]propOp(nil), ops...)
		for i := range renamed {
			if renamed[i].kind == "activity" {
				renamed[i].name = "renamed-" + renamed[i].name
				break
			}
		}
		// 1: change the first timer duration in code.
		retimed := append([]propOp(nil), ops...)
		for i := range retimed {
			if retimed[i].kind == "sleep" {
				retimed[i].dur += time.Second
				break
			}
		}
		// 2: history has an extra timer the code never asks for.
		extraTimer := append([]domain.Event(nil), history...)
		extraTimer = append(extraTimer,
			domain.Event{
				ExecutionID: exec.ID, Seq: int64(len(history) + 1), Type: domain.EventTimerStarted,
				Payload:   mustPayload(t, domain.TimerStarted{DurationNs: int64(time.Minute), FireAt: replayBase}),
				CreatedAt: replayBase,
			},
			domain.Event{
				ExecutionID: exec.ID, Seq: int64(len(history) + 2), Type: domain.EventTimerFired,
				Payload:   mustPayload(t, domain.TimerFired{FiredAt: replayBase}),
				CreatedAt: replayBase,
			},
		)
		// 3: history has an extra completed activity the code never calls.
		extraActivity := append([]domain.Event(nil), history...)
		extraActivity = append(extraActivity,
			domain.Event{
				ExecutionID: exec.ID, Seq: int64(len(history) + 1), Type: domain.EventActivityScheduled,
				Payload:   mustPayload(t, domain.ActivityScheduled{Name: "ghost"}),
				CreatedAt: replayBase,
			},
			domain.Event{
				ExecutionID: exec.ID, Seq: int64(len(history) + 2), Type: domain.EventActivityCompleted,
				Payload:   mustPayload(t, domain.ActivityCompleted{Name: "ghost", Result: json.RawMessage(`null`)}),
				CreatedAt: replayBase,
			},
		)

		cases := []struct {
			name    string
			ops     []propOp
			history []domain.Event
		}{
			{"renamed activity", renamed, history},
			{"changed timer", retimed, history},
			{"extra timer", ops, extraTimer},
			{"extra activity", ops, extraActivity},
		}
		for _, tc := range cases {
			cmds := replayPlan(t, exec, tc.history, tc.ops)
			if len(cmds) != 1 {
				t.Fatalf("seed %d %s: got %d commands, want one failure: %+v",
					seed, tc.name, len(cmds), cmds)
			}
			fail, ok := cmds[0].(failWorkflow)
			if !ok {
				t.Fatalf("seed %d %s: command = %T, want failWorkflow", seed, tc.name, cmds[0])
			}
			if !errors.Is(fail.err, ErrNonDeterministic) {
				t.Fatalf("seed %d %s: error = %v, want ErrNonDeterministic", seed, tc.name, fail.err)
			}
		}
	}
}

// TestReplayBlocksAtNextStepProperty truncates history in the middle of a
// plan and requires exactly one schedule decision for the next activity, with
// a key derived from its position.
func TestReplayBlocksAtNextStepProperty(t *testing.T) {
	t.Parallel()

	for seed := range 60 {
		rng := rand.New(rand.NewSource(int64(seed) + 201))
		ops := randomPlan(rng)
		exec := propExecution(seed + 2000)
		history := planHistory(t, exec.ID, replayBase, ops)

		// Keep the start event and the first activity's schedule+completion.
		// The next plan step has no history yet, so replay must decide it.
		var prefix []domain.Event
		activityIdx := -1
		for _, e := range history {
			prefix = append(prefix, e)
			if e.Type == domain.EventActivityCompleted {
				activityIdx++
				break
			}
		}
		if activityIdx < 0 {
			continue
		}

		cmds := replayPlan(t, exec, prefix, ops)
		if len(cmds) != 1 {
			t.Fatalf("seed %d: got %d commands, want one schedule: %+v", seed, len(cmds), cmds)
		}
		switch next := ops[1]; next.kind {
		case "activity":
			sched, ok := cmds[0].(scheduleActivity)
			if !ok {
				t.Fatalf("seed %d: command = %T, want scheduleActivity", seed, cmds[0])
			}
			if sched.name != next.name {
				t.Fatalf("seed %d: scheduled %q, want %q", seed, sched.name, next.name)
			}
			if want := idempotencyKey(exec.ID, 1, next.name); sched.idempotencyKey != want {
				t.Fatalf("seed %d: key = %q, want %q", seed, sched.idempotencyKey, want)
			}
		case "sleep":
			timer, ok := cmds[0].(startTimer)
			if !ok {
				t.Fatalf("seed %d: command = %T, want startTimer", seed, cmds[0])
			}
			if timer.duration != next.dur || timer.index != 0 {
				t.Fatalf("seed %d: timer = %+v, want duration %s index 0", seed, timer, next.dur)
			}
		default:
			t.Fatalf("seed %d: unexpected second op %q", seed, next.kind)
		}
	}
}

// TestReplayBlocksAtNextActivity checks the activity-index part of the
// blocking contract with a fixed two-activity plan.
func TestReplayBlocksAtNextActivity(t *testing.T) {
	t.Parallel()

	ops := []propOp{
		{kind: "activity", name: "alpha"},
		{kind: "activity", name: "beta"},
	}
	exec := propExecution(7000)
	history := planHistory(t, exec.ID, replayBase, ops)
	prefix := history[:3] // start, schedule alpha, complete alpha

	cmds := replayPlan(t, exec, prefix, ops)
	if len(cmds) != 1 {
		t.Fatalf("got %d commands, want one schedule: %+v", len(cmds), cmds)
	}
	sched, ok := cmds[0].(scheduleActivity)
	if !ok {
		t.Fatalf("command = %T, want scheduleActivity", cmds[0])
	}
	if sched.name != "beta" {
		t.Fatalf("scheduled %q, want beta", sched.name)
	}
	if want := idempotencyKey(exec.ID, 1, "beta"); sched.idempotencyKey != want {
		t.Fatalf("key = %q, want %q", sched.idempotencyKey, want)
	}
}

// TestIdempotencyKeysProperty checks stability, shape and uniqueness of the
// deterministic keys across randomly generated executions and call positions.
func TestIdempotencyKeysProperty(t *testing.T) {
	t.Parallel()

	seen := make(map[string]string)
	for seed := range 100 {
		rng := rand.New(rand.NewSource(int64(seed) + 301))
		execID := uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("keys-%d", seed)))
		for i := range 40 {
			name := propNames[rng.Intn(len(propNames))]
			key := idempotencyKey(execID, i, name)
			if again := idempotencyKey(execID, i, name); key != again {
				t.Fatalf("seed %d: key changed between calls: %q != %q", seed, key, again)
			}
			if len(key) != sha256.Size*2 {
				t.Fatalf("seed %d: key %q is %d chars, want %d", seed, key, len(key), sha256.Size*2)
			}
			if _, err := hex.DecodeString(key); err != nil {
				t.Fatalf("seed %d: key %q is not hex: %v", seed, key, err)
			}
			triple := fmt.Sprintf("%s:%d:%s", execID, i, name)
			if prev, ok := seen[key]; ok && prev != triple {
				t.Fatalf("key collision: %q used by %q and %q", key, prev, triple)
			}
			seen[key] = triple
		}
	}
}

// signalHistory records signals in the given order. Cancellation, when
// requested, is appended either before or after the signals.
func signalHistory(t *testing.T, execID uuid.UUID, signals []struct {
	name    string
	payload string
}, cancelFirst, cancelLast bool) []domain.Event {
	t.Helper()

	seq := 0
	events := make([]domain.Event, 0, len(signals)+2)
	add := func(typ domain.EventType, payload json.RawMessage) {
		seq++
		events = append(events, domain.Event{
			ExecutionID: execID, Seq: int64(seq), Type: typ, Payload: payload, CreatedAt: replayBase,
		})
	}
	add(domain.EventExecutionStarted, mustPayload(t, domain.ExecutionStarted{
		Workflow: "signals", Version: 1, StartedAt: replayBase,
	}))
	if cancelFirst {
		add(domain.EventWorkflowCancelRequested, mustPayload(t, domain.WorkflowCancelRequested{Reason: "test"}))
	}
	for _, sig := range signals {
		add(domain.EventSignalReceived, mustPayload(t, domain.SignalReceived{
			Name: sig.name, Payload: json.RawMessage(sig.payload),
		}))
	}
	if cancelLast {
		add(domain.EventWorkflowCancelRequested, mustPayload(t, domain.WorkflowCancelRequested{Reason: "test"}))
	}
	return events
}

// TestSignalMailboxFIFOProperty requires queued signals to be delivered per
// name in arrival order, regardless of how the signals interleave in history
// or whether a cancellation was requested.
func TestSignalMailboxFIFOProperty(t *testing.T) {
	t.Parallel()

	names := []string{"alpha", "beta"}
	for seed := range 80 {
		rng := rand.New(rand.NewSource(int64(seed) + 401))
		exec := propExecution(seed + 3000)

		var signals []struct {
			name    string
			payload string
		}
		sent := map[string][]string{}
		for i := range rng.Intn(9) {
			name := names[rng.Intn(len(names))]
			payload := fmt.Sprintf(`{"n":%d}`, i)
			signals = append(signals, struct {
				name    string
				payload string
			}{name, payload})
			sent[name] = append(sent[name], payload)
		}
		consume := map[string]int{}
		for _, name := range names {
			consume[name] = rng.Intn(len(sent[name]) + 1)
		}

		workflow := func(ctx *sdk.Context, _ json.RawMessage) (any, error) {
			var got []string
			for _, name := range names {
				for range consume[name] {
					var payload json.RawMessage
					if err := ctx.WaitForSignal(name).Get(&payload); err != nil {
						return nil, err
					}
					got = append(got, name+"="+string(payload))
				}
			}
			return got, nil
		}

		for _, cancelFirst := range []bool{false, true} {
			history := signalHistory(t, exec.ID, signals, cancelFirst, false)
			run := func() []command {
				r, err := newReplay(exec, history)
				if err != nil {
					t.Fatalf("seed %d: newReplay: %v", seed, err)
				}
				return runWorkflow(workflow, r, nil)
			}
			first, second := run(), run()
			if !reflect.DeepEqual(first, second) {
				t.Fatalf("seed %d: signal replay differs between runs", seed)
			}
			if len(first) != 1 {
				t.Fatalf("seed %d: got %d commands, want completion: %+v", seed, len(first), first)
			}
			done, ok := first[0].(completeWorkflow)
			if !ok {
				t.Fatalf("seed %d: command = %T, want completeWorkflow", seed, first[0])
			}
			var got []string
			if err := json.Unmarshal(done.result, &got); err != nil {
				t.Fatalf("seed %d: decode result: %v", seed, err)
			}

			// Expected values are the per-name prefix in arrival order.
			var want []string
			for _, name := range names {
				for i := 0; i < consume[name]; i++ {
					want = append(want, name+"="+sent[name][i])
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("seed %d: signals = %v, want %v", seed, got, want)
			}
		}
	}
}

// TestSignalCancellationProperty requires a wait on an empty mailbox to
// return ErrCancelled once cancellation was requested, while already queued
// signals are still consumed first.
func TestSignalCancellationProperty(t *testing.T) {
	t.Parallel()

	for seed := range 40 {
		exec := propExecution(seed + 4000)
		payload := fmt.Sprintf(`{"n":%d}`, seed)
		signals := []struct {
			name    string
			payload string
		}{{"approval", payload}}

		workflow := func(ctx *sdk.Context, _ json.RawMessage) (any, error) {
			// Consume the queued signal, then wait on an empty mailbox.
			if err := ctx.WaitForSignal("approval").Get(nil); err != nil {
				return nil, err
			}
			if err := ctx.WaitForSignal("approval").Get(nil); err != nil {
				return nil, err
			}
			return "unreachable", nil
		}

		for _, cancelFirst := range []bool{false, true} {
			history := signalHistory(t, exec.ID, signals, cancelFirst, !cancelFirst)
			r, err := newReplay(exec, history)
			if err != nil {
				t.Fatalf("seed %d: newReplay: %v", seed, err)
			}
			cmds := runWorkflow(workflow, r, nil)
			if len(cmds) != 1 {
				t.Fatalf("seed %d: got %d commands, want one failure: %+v", seed, len(cmds), cmds)
			}
			fail, ok := cmds[0].(failWorkflow)
			if !ok {
				t.Fatalf("seed %d: command = %T, want failWorkflow", seed, cmds[0])
			}
			if !errors.Is(fail.err, sdk.ErrCancelled) {
				t.Fatalf("seed %d: error = %v, want ErrCancelled", seed, fail.err)
			}
		}
	}
}

// TestSignalWaitBlocksWithoutCancel is the counterexample: an empty mailbox
// with no cancellation must block, producing no commands, not fail.
func TestSignalWaitBlocksWithoutCancel(t *testing.T) {
	t.Parallel()

	exec := propExecution(5000)
	history := signalHistory(t, exec.ID, nil, false, false)
	workflow := func(ctx *sdk.Context, _ json.RawMessage) (any, error) {
		if err := ctx.WaitForSignal("approval").Get(nil); err != nil {
			return nil, err
		}
		return "unreachable", nil
	}
	r, err := newReplay(exec, history)
	if err != nil {
		t.Fatalf("newReplay: %v", err)
	}
	if cmds := runWorkflow(workflow, r, nil); len(cmds) != 0 {
		t.Fatalf("blocked signal produced commands: %+v", cmds)
	}
}

// TestPlanObservationsAreStable is a small sanity check that the generated
// workflow really exercises the deterministic clock, UUID and random source.
func TestPlanObservationsAreStable(t *testing.T) {
	t.Parallel()

	ops := []propOp{
		{kind: "uuid"}, {kind: "rand"}, {kind: "now"},
		{kind: "activity", name: "alpha"},
		{kind: "sleep", dur: time.Minute},
		{kind: "now"},
	}
	exec := propExecution(6000)
	history := planHistory(t, exec.ID, replayBase, ops)

	first := replayPlan(t, exec, history, ops)
	second := replayPlan(t, exec, history, ops)
	if !reflect.DeepEqual(first, second) {
		t.Fatal("plan observations differ between replays")
	}
	done := first[0].(completeWorkflow)
	var got []string
	if err := json.Unmarshal(done.result, &got); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	if !strings.HasPrefix(got[0], "uuid:") || !strings.HasPrefix(got[1], "rand:") {
		t.Fatalf("unexpected observations: %v", got)
	}
	if got[2] != "now:"+replayBase.Format(time.RFC3339Nano) {
		t.Fatalf("clock before sleep = %q, want %v", got[2], replayBase)
	}
	if got[5] != "now:"+replayBase.Add(time.Minute).Format(time.RFC3339Nano) {
		t.Fatalf("clock after sleep = %q, want %v", got[5], replayBase.Add(time.Minute))
	}
}
