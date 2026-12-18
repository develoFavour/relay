package engine

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"time"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/develoFavour/relay/sdk"
	"github.com/google/uuid"
)

// ErrNonDeterministic means workflow code took a different path than the
// recorded history. It almost always means the code changed underneath an
// in-flight execution.
var ErrNonDeterministic = errors.New("non-deterministic workflow")

// blocked unwinds a workflow that is waiting on a durable side effect.
// It uses panic/recover so user error handling cannot swallow it.
type blocked struct{}

// activityRecord is the history of one activity call, rebuilt from events.
type activityRecord struct {
	name         string
	scheduled    bool
	done         bool
	failed       bool
	compensation bool
	result       json.RawMessage
	err          string
}

// timerRecord is the history of one durable sleep.
type timerRecord struct {
	duration time.Duration
	fired    bool
	firedAt  time.Time
}

// replay is a deterministic view of one execution's history. It
// implements sdk.Executor: every call either returns a recorded value or
// records a new decision.
type replay struct {
	execution    domain.Execution
	startedAt    time.Time
	logicalNow   time.Time
	cancelled    bool
	cancelReason string
	records      []activityRecord
	timers       []timerRecord
	signals      map[string][]json.RawMessage
	next         int // index of the next activity call
	nextTimer    int // index of the next timer call
	commands     []command
	rand         *rand.Rand
	uuidCounter  uint64
}

func newReplay(exec domain.Execution, history []domain.Event) (*replay, error) {
	r := &replay{execution: exec, signals: make(map[string][]json.RawMessage)}
	for _, e := range history {
		switch e.Type {
		case domain.EventExecutionStarted:
			p, err := domain.DecodePayload[domain.ExecutionStarted](e)
			if err != nil {
				return nil, err
			}
			r.startedAt = p.StartedAt

		case domain.EventActivityScheduled:
			p, err := domain.DecodePayload[domain.ActivityScheduled](e)
			if err != nil {
				return nil, err
			}
			r.records = append(r.records, activityRecord{
				name: p.Name, scheduled: true, compensation: p.Compensation,
			})

		case domain.EventActivityCompleted:
			p, err := domain.DecodePayload[domain.ActivityCompleted](e)
			if err != nil {
				return nil, err
			}
			rec, err := r.lastOpenRecord(p.Name)
			if err != nil {
				return nil, err
			}
			rec.done = true
			rec.result = p.Result

		case domain.EventActivityFailed:
			p, err := domain.DecodePayload[domain.ActivityFailed](e)
			if err != nil {
				return nil, err
			}
			rec, err := r.lastOpenRecord(p.Name)
			if err != nil {
				return nil, err
			}
			rec.failed = true
			rec.err = p.Error

		case domain.EventTimerStarted:
			p, err := domain.DecodePayload[domain.TimerStarted](e)
			if err != nil {
				return nil, err
			}
			r.timers = append(r.timers, timerRecord{duration: time.Duration(p.DurationNs)})

		case domain.EventTimerFired:
			p, err := domain.DecodePayload[domain.TimerFired](e)
			if err != nil {
				return nil, err
			}
			if len(r.timers) == 0 || r.timers[len(r.timers)-1].fired {
				return nil, fmt.Errorf("%w: timer fired without a pending timer", domain.ErrCorruptHistory)
			}
			rec := &r.timers[len(r.timers)-1]
			rec.fired = true
			rec.firedAt = p.FiredAt

		case domain.EventSignalReceived:
			p, err := domain.DecodePayload[domain.SignalReceived](e)
			if err != nil {
				return nil, err
			}
			r.signals[p.Name] = append(r.signals[p.Name], p.Payload)

		case domain.EventWorkflowCancelRequested:
			p, err := domain.DecodePayload[domain.WorkflowCancelRequested](e)
			if err != nil {
				return nil, err
			}
			// The first request wins; later ones are no-ops.
			if !r.cancelled {
				r.cancelled = true
				r.cancelReason = p.Reason
			}
		}
	}

	if r.startedAt.IsZero() {
		r.startedAt = exec.CreatedAt
	}
	r.logicalNow = r.startedAt
	seed := sha256.Sum256(exec.ID[:])
	r.rand = rand.New(rand.NewSource(int64(binary.BigEndian.Uint64(seed[:8]))))
	return r, nil
}

// lastOpenRecord returns the record a completion event belongs to.
func (r *replay) lastOpenRecord(name string) (*activityRecord, error) {
	if len(r.records) == 0 {
		return nil, fmt.Errorf("%w: completion for %q without a scheduled activity", domain.ErrCorruptHistory, name)
	}
	rec := &r.records[len(r.records)-1]
	if rec.name != name || !rec.scheduled || rec.done || rec.failed {
		return nil, fmt.Errorf("%w: unexpected completion for %q", domain.ErrCorruptHistory, name)
	}
	return rec, nil
}

// Cancelled reports whether a cancellation was requested in history.
func (r *replay) Cancelled() bool { return r.cancelled }

// Now returns the logical workflow clock: the recorded start time advanced
// by every fired timer consumed so far. It is identical on every replay.
func (r *replay) Now() time.Time { return r.logicalNow }

// Rand returns the deterministic random source.
func (r *replay) Rand() *rand.Rand { return r.rand }

// NewUUID derives stable UUIDs from the execution ID and a call counter.
func (r *replay) NewUUID() uuid.UUID {
	r.uuidCounter++
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], r.uuidCounter)
	return uuid.NewSHA1(r.execution.ID, counter[:])
}

// Activity returns the recorded result for this call, or records a new
// schedule decision and blocks. It panics with blocked when the workflow
// must wait for a side effect.
func (r *replay) Activity(name string, input json.RawMessage, compensation bool) (json.RawMessage, error) {
	idx := r.next
	r.next++

	if idx >= len(r.records) {
		r.commands = append(r.commands, scheduleActivity{
			name:           name,
			input:          input,
			idempotencyKey: idempotencyKey(r.execution.ID, idx, name),
			compensation:   compensation,
		})
		panic(blocked{})
	}

	rec := r.records[idx]
	if rec.name != name {
		return nil, fmt.Errorf("%w: activity #%d is %q in history but %q in workflow",
			ErrNonDeterministic, idx, rec.name, name)
	}
	if rec.compensation != compensation {
		return nil, fmt.Errorf("%w: activity #%d compensation flag changed", ErrNonDeterministic, idx)
	}
	switch {
	case rec.failed:
		return nil, errors.New(rec.err)
	case rec.done:
		return rec.result, nil
	default: // scheduled, still running
		panic(blocked{})
	}
}

// Sleep returns immediately for a fired timer, blocks for a pending one,
// and records a new timer decision when none exists yet.
func (r *replay) Sleep(d time.Duration) error {
	idx := r.nextTimer
	r.nextTimer++

	if idx < len(r.timers) {
		rec := r.timers[idx]
		if rec.duration != d {
			return fmt.Errorf("%w: timer #%d is %s in history but %s in workflow",
				ErrNonDeterministic, idx, rec.duration, d)
		}
		if !rec.fired {
			panic(blocked{})
		}
		if rec.firedAt.After(r.logicalNow) {
			r.logicalNow = rec.firedAt
		}
		return nil
	}

	r.commands = append(r.commands, startTimer{duration: d, index: idx})
	panic(blocked{})
}

// Signal consumes the next queued payload for name, or blocks until one
// arrives. Signals sent early are queued in history and consumed in order.
func (r *replay) Signal(name string) (json.RawMessage, error) {
	queue := r.signals[name]
	if len(queue) == 0 {
		if r.cancelled {
			return nil, sdk.ErrCancelled
		}
		panic(blocked{})
	}
	r.signals[name] = queue[1:]
	return queue[0], nil
}

// idempotencyKey is stable across retries and replays of the same
// logical step, which is what makes at-least-once execution safe.
func idempotencyKey(execID uuid.UUID, index int, name string) string {
	h := sha256.New()
	h.Write(execID[:])
	fmt.Fprintf(h, ":%d:%s", index, name)
	return hex.EncodeToString(h.Sum(nil))
}

// runWorkflow replays fn and returns the decisions it produced before
// returning or blocking. A blocked workflow unwinds via panic; any other
// panic is re-raised.
func runWorkflow(fn sdk.WorkflowFunc, r *replay, input json.RawMessage) (cmds []command) {
	ctx := sdk.NewContext(r)
	defer func() {
		if v := recover(); v != nil {
			if _, ok := v.(blocked); ok {
				cmds = r.commands
				return
			}
			panic(v)
		}
	}()

	result, err := fn(ctx, input)
	if err != nil {
		return append(r.commands, failWorkflow{err: err})
	}
	if r.next != len(r.records) {
		return append(r.commands, failWorkflow{err: fmt.Errorf(
			"%w: workflow finished after %d activity calls but history has %d",
			ErrNonDeterministic, r.next, len(r.records))})
	}
	if r.nextTimer != len(r.timers) {
		return append(r.commands, failWorkflow{err: fmt.Errorf(
			"%w: workflow finished after %d timer calls but history has %d",
			ErrNonDeterministic, r.nextTimer, len(r.timers))})
	}
	payload, marshalErr := json.Marshal(result)
	if marshalErr != nil {
		return append(r.commands, failWorkflow{err: fmt.Errorf("encode workflow result: %w", marshalErr)})
	}
	return append(r.commands, completeWorkflow{result: payload})
}
