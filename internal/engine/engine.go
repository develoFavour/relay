// Package engine is Relay's core: it replays workflows against the event
// history and turns their decisions into durable events.
package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/develoFavour/relay/internal/metrics"
	"github.com/develoFavour/relay/internal/store"
	"github.com/develoFavour/relay/sdk"
	"github.com/google/uuid"
)

const (
	defaultActivityTimeout = 30 * time.Second
	defaultMaxAttempts     = 5
)

// ChaosGate can inject latency or failures before an activity attempt.
// internal/chaos.Controller implements it; nil disables it.
type ChaosGate interface {
	BeforeActivity(ctx context.Context) error
}

// Config tunes engine behavior. Zero values get sensible defaults.
type Config struct {
	// ActivityTimeout bounds a single activity attempt.
	ActivityTimeout time.Duration
	// MaxAttempts is how often a task may be retried.
	MaxAttempts int
	// Clock is injectable for deterministic tests.
	Clock func() time.Time
	// Chaos injects failures for demos and tests.
	Chaos ChaosGate
	// Metrics records terminal execution outcomes. Nil disables recording.
	Metrics *metrics.Metrics
}

// Engine turns durable tasks into event-log appends.
type Engine struct {
	store    store.Store
	registry *Registry
	log      *slog.Logger
	cfg      Config
	metrics  *metrics.Metrics
}

// New builds an engine. log must not be nil.
func New(st store.Store, reg *Registry, log *slog.Logger, cfg Config) *Engine {
	if cfg.ActivityTimeout <= 0 {
		cfg.ActivityTimeout = defaultActivityTimeout
	}
	if cfg.MaxAttempts <= 0 {
		cfg.MaxAttempts = defaultMaxAttempts
	}
	if cfg.Clock == nil {
		cfg.Clock = time.Now
	}
	return &Engine{store: st, registry: reg, log: log, cfg: cfg, metrics: cfg.Metrics}
}

// WorkflowInfo describes one registered workflow for discovery endpoints.
type WorkflowInfo struct {
	Name    string `json:"name"`
	Version int    `json:"version"`
}

// Workflows lists the registered workflow versions in stable order.
func (e *Engine) Workflows() []WorkflowInfo {
	keys := e.registry.Workflows()
	out := make([]WorkflowInfo, len(keys))
	for i, key := range keys {
		out[i] = WorkflowInfo{Name: key.Name, Version: key.Version}
	}
	return out
}

// StartRequest describes a new execution.
type StartRequest struct {
	Workflow       string
	Version        int
	Input          json.RawMessage
	IdempotencyKey string
	// OwnerID is the account that owns the execution. The zero UUID is the
	// operator scope used by bearer-token and unauthenticated callers.
	OwnerID uuid.UUID
}

// Start creates an execution and enqueues its first workflow task.
// When req.IdempotencyKey is set and an execution was already created with
// that key, Start returns the existing execution.
func (e *Engine) Start(ctx context.Context, req StartRequest) (domain.Execution, error) {
	exec, _, err := e.StartIdempotent(ctx, req)
	return exec, err
}

// StartIdempotent creates an execution or returns an existing one matching
// req.IdempotencyKey. The bool reports whether a new execution was created.
func (e *Engine) StartIdempotent(ctx context.Context, req StartRequest) (domain.Execution, bool, error) {
	if req.Workflow == "" {
		return domain.Execution{}, false, fmt.Errorf("%w: workflow is required", domain.ErrInvalid)
	}
	if req.Version < 1 {
		return domain.Execution{}, false, fmt.Errorf("%w: version must be >= 1", domain.ErrInvalid)
	}
	if len(req.Input) == 0 {
		req.Input = json.RawMessage(`{}`)
	}
	if !json.Valid(req.Input) {
		return domain.Execution{}, false, fmt.Errorf("%w: input must be valid JSON", domain.ErrInvalid)
	}
	if _, ok := e.registry.Workflow(req.Workflow, req.Version); !ok {
		return domain.Execution{}, false, fmt.Errorf("%w: workflow %q v%d is not registered",
			domain.ErrInvalid, req.Workflow, req.Version)
	}

	if req.IdempotencyKey != "" {
		existing, err := e.store.GetExecutionByIdempotencyKey(ctx, req.IdempotencyKey, req.OwnerID)
		if err == nil {
			return existing, false, nil
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return domain.Execution{}, false, err
		}
	}

	now := e.cfg.Clock().UTC()
	execID := uuid.New()
	payload, err := domain.EncodePayload(domain.ExecutionStarted{
		Workflow: req.Workflow, Version: req.Version, Input: req.Input, StartedAt: now,
	})
	if err != nil {
		return domain.Execution{}, false, err
	}

	exec := domain.Execution{
		ID:              execID,
		OwnerID:         req.OwnerID,
		WorkflowName:    req.Workflow,
		WorkflowVersion: req.Version,
		Status:          domain.StatusPending,
		Input:           req.Input,
		IdempotencyKey:  req.IdempotencyKey,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	events := []domain.Event{{
		ExecutionID: execID, Type: domain.EventExecutionStarted, Payload: payload, CreatedAt: now,
	}}
	tasks := []domain.Task{e.newWorkflowTask(execID, now)}

	if err := e.store.CreateExecution(ctx, exec, events, tasks); err != nil {
		if errors.Is(err, domain.ErrDuplicate) && req.IdempotencyKey != "" {
			existing, lookupErr := e.store.GetExecutionByIdempotencyKey(ctx, req.IdempotencyKey, req.OwnerID)
			if lookupErr == nil {
				return existing, false, nil
			}
		}
		return domain.Execution{}, false, err
	}
	return exec, true, nil
}

// ProcessWorkflowTask replays one execution and persists its decisions.
// A stale replay is discarded: the newer history will re-derive them.
func (e *Engine) ProcessWorkflowTask(ctx context.Context, task domain.Task) error {
	exec, err := e.store.GetExecution(ctx, task.ExecutionID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil // execution was deleted; nothing to do
	}
	if err != nil {
		return err
	}
	if exec.Status.Terminal() {
		return nil
	}

	history, err := e.store.LoadEvents(ctx, exec.ID)
	if err != nil {
		return err
	}

	fn, ok := e.registry.Workflow(exec.WorkflowName, exec.WorkflowVersion)
	if !ok {
		return e.failExecution(ctx, exec, fmt.Errorf(
			"workflow %q v%d is not registered", exec.WorkflowName, exec.WorkflowVersion))
	}

	r, err := newReplay(exec, history)
	if err != nil {
		return e.failExecution(ctx, exec, err)
	}

	cmds := runWorkflow(fn, r, exec.Input)
	d := decision{commands: cmds, cancelled: r.cancelled, reason: r.cancelReason}
	if len(d.commands) == 0 {
		if d.cancelled {
			// Leave the projection in cancelling: the workflow is blocked on
			// work that will finish (or expire) later.
			return nil
		}
		// Blocked on a signal: nothing to append, but the projection should
		// say the execution is waiting, not pending.
		return e.markWaiting(ctx, exec)
	}
	return e.applyCommands(ctx, exec, d)
}

// markWaiting updates the projection for a workflow blocked on a signal.
// Only statuses that can legally enter waiting are updated; a stale task
// replaying compensation while the workflow is compensating must not flip
// the projection back to waiting.
func (e *Engine) markWaiting(ctx context.Context, exec domain.Execution) error {
	if exec.Status == domain.StatusWaiting || !exec.Status.CanTransitionTo(domain.StatusWaiting) {
		return nil
	}
	_, err := e.store.AppendEvents(ctx, store.AppendRequest{
		ExecutionID: exec.ID,
		ExpectedSeq: exec.CurrentSeq,
		Projection:  &store.ExecutionProjection{Status: domain.StatusWaiting},
	})
	if errors.Is(err, domain.ErrConcurrentUpdate) {
		return nil // a newer worker owns the projection
	}
	return err
}

// ProcessActivityTask executes one side effect and records its outcome.
// A returned error means the attempt failed and the task should be retried.
func (e *Engine) ProcessActivityTask(ctx context.Context, task domain.Task) error {
	var payload domain.ActivityTaskPayload
	if err := json.Unmarshal(task.Payload, &payload); err != nil {
		return fmt.Errorf("decode activity task %s: %w", task.ID, err)
	}

	fn, ok := e.registry.Activity(payload.Name)
	if !ok {
		return e.appendActivityFailure(ctx, task.ExecutionID, payload.Name, payload.IdempotencyKey,
			fmt.Errorf("activity %q is not registered", payload.Name))
	}

	actCtx, cancel := context.WithTimeout(ctx, e.cfg.ActivityTimeout)
	defer cancel()

	if e.cfg.Chaos != nil {
		if err := e.cfg.Chaos.BeforeActivity(actCtx); err != nil {
			// Treated like any transient failure: the worker retries.
			return err
		}
	}

	out, err := fn(actCtx, sdk.ActivityInput{
		Payload:        payload.Input,
		IdempotencyKey: payload.IdempotencyKey,
	})
	if err != nil {
		return err
	}
	result, err := json.Marshal(out)
	if err != nil {
		return e.appendActivityFailure(ctx, task.ExecutionID, payload.Name, payload.IdempotencyKey,
			fmt.Errorf("encode activity result: %w", err))
	}

	completed, err := domain.EncodePayload(domain.ActivityCompleted{Name: payload.Name, Result: result})
	if err != nil {
		return err
	}
	return e.appendFact(ctx, task.ExecutionID, domain.EventActivityCompleted, completed, payload.IdempotencyKey)
}

// FailActivity records a permanent activity failure and wakes the
// workflow so it can handle the error (retry, compensate, or fail).
func (e *Engine) FailActivity(ctx context.Context, task domain.Task, cause error) error {
	var payload domain.ActivityTaskPayload
	if err := json.Unmarshal(task.Payload, &payload); err != nil {
		return fmt.Errorf("decode activity task %s: %w", task.ID, err)
	}
	return e.appendActivityFailure(ctx, task.ExecutionID, payload.Name, payload.IdempotencyKey, cause)
}

// Cancel requests cancellation. It is durable but not terminal: the
// workflow wakes up, stops forward progress, runs any saga compensation,
// and is finalized as cancelled afterwards. Cancelling an execution that is
// already stopping or terminal is a no-op.
func (e *Engine) Cancel(ctx context.Context, id uuid.UUID, reason string) error {
	const maxRetries = 5
	for range maxRetries {
		exec, err := e.store.GetExecution(ctx, id)
		if err != nil {
			return err
		}
		if exec.Status.Terminal() || exec.Status == domain.StatusCancelling {
			return nil
		}

		payload, err := domain.EncodePayload(domain.WorkflowCancelRequested{Reason: reason})
		if err != nil {
			return err
		}
		now := e.cfg.Clock().UTC()
		_, err = e.store.AppendEvents(ctx, store.AppendRequest{
			ExecutionID: id,
			ExpectedSeq: exec.CurrentSeq,
			Events: []domain.Event{{
				ExecutionID: id, Type: domain.EventWorkflowCancelRequested,
				Payload: payload, CreatedAt: now,
			}},
			Tasks:      []domain.Task{e.newWorkflowTask(id, now)},
			Projection: &store.ExecutionProjection{Status: domain.StatusCancelling},
		})
		if errors.Is(err, domain.ErrConcurrentUpdate) {
			continue
		}
		return err
	}
	return fmt.Errorf("cancel execution: %w", domain.ErrConcurrentUpdate)
}

// ProcessTimerTask fires a durable timer and wakes its workflow.
// The timer task's idempotency key makes a duplicate fire a no-op.
func (e *Engine) ProcessTimerTask(ctx context.Context, task domain.Task) error {
	payload, err := domain.EncodePayload(domain.TimerFired{FiredAt: e.cfg.Clock().UTC()})
	if err != nil {
		return err
	}
	return e.appendFact(ctx, task.ExecutionID, domain.EventTimerFired, payload, task.IdempotencyKey)
}

// Signal delivers an external event to a workflow. The signal is recorded
// in history even if the workflow is not waiting yet, so it is never lost;
// a workflow task re-runs the workflow to consume it.
func (e *Engine) Signal(ctx context.Context, id uuid.UUID, name string, payload json.RawMessage) error {
	if name == "" {
		return fmt.Errorf("%w: signal name is required", domain.ErrInvalid)
	}
	if len(payload) == 0 {
		payload = json.RawMessage("null")
	}
	if !json.Valid(payload) {
		return fmt.Errorf("%w: signal payload must be valid JSON", domain.ErrInvalid)
	}

	exec, err := e.store.GetExecution(ctx, id)
	if err != nil {
		return err
	}
	if exec.Status.Terminal() || exec.Status == domain.StatusCancelling {
		return fmt.Errorf("%w: execution is %s", domain.ErrInvalid, exec.Status)
	}

	eventPayload, err := domain.EncodePayload(domain.SignalReceived{Name: name, Payload: payload})
	if err != nil {
		return err
	}
	return e.appendFact(ctx, id, domain.EventSignalReceived, eventPayload, "")
}

// FailExecution records a terminal failure for an execution.
func (e *Engine) FailExecution(ctx context.Context, id uuid.UUID, cause error) error {
	exec, err := e.store.GetExecution(ctx, id)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if exec.Status.Terminal() {
		return nil
	}
	return e.failExecution(ctx, exec, cause)
}

func (e *Engine) newWorkflowTask(execID uuid.UUID, now time.Time) domain.Task {
	return domain.Task{
		ID:          uuid.New(),
		ExecutionID: execID,
		Kind:        domain.TaskWorkflow,
		Status:      domain.TaskPending,
		// VisibleAt is left zero: the store makes it immediately visible
		// using the database clock, which avoids app/db clock skew.
		MaxAttempts: e.cfg.MaxAttempts,
		CreatedAt:   now,
	}
}

// applyCommands converts replay decisions into events and tasks and commits
// them atomically. When cancellation was requested, a workflow that finishes
// is finalized as cancelled instead of completed or failed.
func (e *Engine) applyCommands(ctx context.Context, exec domain.Execution, d decision) error {
	if len(d.commands) == 0 {
		return nil
	}
	now := e.cfg.Clock().UTC()

	var (
		events []domain.Event
		tasks  []domain.Task
		proj   *store.ExecutionProjection
	)
	for _, cmd := range d.commands {
		current := exec.Status
		if proj != nil {
			current = proj.Status
		}
		switch c := cmd.(type) {
		case scheduleActivity:
			payload, err := domain.EncodePayload(domain.ActivityScheduled{
				Name: c.name, Input: c.input, IdempotencyKey: c.idempotencyKey,
				Compensation: c.compensation,
			})
			if err != nil {
				return err
			}
			events = append(events, domain.Event{
				ExecutionID: exec.ID, Type: domain.EventActivityScheduled, Payload: payload, CreatedAt: now,
			})

			taskPayload, err := domain.EncodePayload(domain.ActivityTaskPayload{
				Name: c.name, Input: c.input, IdempotencyKey: c.idempotencyKey,
			})
			if err != nil {
				return err
			}
			tasks = append(tasks, domain.Task{
				ID:             uuid.New(),
				ExecutionID:    exec.ID,
				Kind:           domain.TaskActivity,
				Name:           c.name,
				Payload:        taskPayload,
				Status:         domain.TaskPending,
				MaxAttempts:    e.cfg.MaxAttempts,
				IdempotencyKey: c.idempotencyKey,
				CreatedAt:      now,
			})
			switch {
			case c.compensation:
				if current.CanTransitionTo(domain.StatusCompensating) {
					proj = &store.ExecutionProjection{Status: domain.StatusCompensating}
				}
			case !d.cancelled && current.CanTransitionTo(domain.StatusRunning):
				// Forward work after a cancel request does not reopen the
				// execution: the projection stays cancelling until the
				// workflow finishes or starts compensating.
				if current != domain.StatusRunning {
					proj = &store.ExecutionProjection{Status: domain.StatusRunning}
				}
			}

		case startTimer:
			fireAt := now.Add(c.duration)
			payload, err := domain.EncodePayload(domain.TimerStarted{
				DurationNs: int64(c.duration), FireAt: fireAt,
			})
			if err != nil {
				return err
			}
			events = append(events, domain.Event{
				ExecutionID: exec.ID, Type: domain.EventTimerStarted, Payload: payload, CreatedAt: now,
			})
			// A timer is just a delayed task: it inherits leases, the
			// reaper, and retries from the queue.
			tasks = append(tasks, domain.Task{
				ID:             uuid.New(),
				ExecutionID:    exec.ID,
				Kind:           domain.TaskTimer,
				Status:         domain.TaskPending,
				VisibleAt:      fireAt,
				MaxAttempts:    e.cfg.MaxAttempts,
				IdempotencyKey: fmt.Sprintf("timer:%s:%d", exec.ID, c.index),
				CreatedAt:      now,
			})
			if !d.cancelled && current.CanTransitionTo(domain.StatusWaiting) {
				proj = &store.ExecutionProjection{Status: domain.StatusWaiting}
			}

		case completeWorkflow:
			if d.cancelled {
				payload, err := domain.EncodePayload(domain.WorkflowCancelled{Reason: d.reason})
				if err != nil {
					return err
				}
				events = append(events, domain.Event{
					ExecutionID: exec.ID, Type: domain.EventWorkflowCancelled, Payload: payload, CreatedAt: now,
				})
				proj = &store.ExecutionProjection{Status: domain.StatusCancelled}
				continue
			}
			payload, err := domain.EncodePayload(domain.WorkflowCompleted{Result: c.result})
			if err != nil {
				return err
			}
			events = append(events, domain.Event{
				ExecutionID: exec.ID, Type: domain.EventWorkflowCompleted, Payload: payload, CreatedAt: now,
			})
			proj = &store.ExecutionProjection{Status: domain.StatusCompleted, Output: c.result}

		case failWorkflow:
			if d.cancelled {
				payload, err := domain.EncodePayload(domain.WorkflowCancelled{
					Reason: d.reason, Error: c.err.Error(),
				})
				if err != nil {
					return err
				}
				events = append(events, domain.Event{
					ExecutionID: exec.ID, Type: domain.EventWorkflowCancelled, Payload: payload, CreatedAt: now,
				})
				proj = &store.ExecutionProjection{Status: domain.StatusCancelled, Error: c.err.Error()}
				continue
			}
			payload, err := domain.EncodePayload(domain.WorkflowFailed{Error: c.err.Error()})
			if err != nil {
				return err
			}
			events = append(events, domain.Event{
				ExecutionID: exec.ID, Type: domain.EventWorkflowFailed, Payload: payload, CreatedAt: now,
			})
			proj = &store.ExecutionProjection{Status: domain.StatusFailed, Error: c.err.Error()}
		}
	}

	_, err := e.store.AppendEvents(ctx, store.AppendRequest{
		ExecutionID: exec.ID,
		ExpectedSeq: exec.CurrentSeq,
		Events:      events,
		Tasks:       tasks,
		Projection:  proj,
	})
	if errors.Is(err, domain.ErrConcurrentUpdate) {
		// Another worker advanced this execution first. Our decisions are
		// stale; the winning worker's task will re-derive them.
		e.log.Debug("discarding stale workflow decisions", "execution", exec.ID)
		return nil
	}
	if err == nil && proj != nil && proj.Status.Terminal() {
		e.metrics.ExecutionFinished(exec.WorkflowName, string(proj.Status))
	}
	return err
}

// appendFact records an activity outcome, which must never be lost.
// Unlike workflow decisions, facts cannot be re-derived, so concurrent
// conflicts are retried instead of discarded. The dedup key makes a
// repeated outcome a no-op instead of a duplicate event.
func (e *Engine) appendFact(ctx context.Context, executionID uuid.UUID, typ domain.EventType, payload json.RawMessage, dedupKey string) error {
	const maxRetries = 5
	var lastErr error
	for range maxRetries {
		exec, err := e.store.GetExecution(ctx, executionID)
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if exec.Status.Terminal() {
			return nil // nothing is waiting for this result anymore
		}

		now := e.cfg.Clock().UTC()
		_, err = e.store.AppendEvents(ctx, store.AppendRequest{
			ExecutionID: exec.ID,
			ExpectedSeq: exec.CurrentSeq,
			DedupKey:    dedupKey,
			Events: []domain.Event{{
				ExecutionID: exec.ID, Type: typ, Payload: payload, CreatedAt: now,
			}},
			Tasks: []domain.Task{e.newWorkflowTask(exec.ID, now)},
			// The projection's status is owned by workflow replay: recording
			// a fact must not briefly overwrite waiting/compensating.
		})
		if err == nil {
			return nil
		}
		if errors.Is(err, domain.ErrDuplicate) {
			// This outcome was already recorded: a duplicate execution is
			// harmless, which is exactly the guarantee we want.
			e.log.Debug("activity outcome already recorded", "execution", executionID, "key", dedupKey)
			return nil
		}
		if !errors.Is(err, domain.ErrConcurrentUpdate) {
			return err
		}
		lastErr = err
	}
	return fmt.Errorf("append %s: %w", typ, lastErr)
}

func (e *Engine) appendActivityFailure(ctx context.Context, executionID uuid.UUID, name, dedupKey string, cause error) error {
	payload, err := domain.EncodePayload(domain.ActivityFailed{Name: name, Error: cause.Error()})
	if err != nil {
		return err
	}
	return e.appendFact(ctx, executionID, domain.EventActivityFailed, payload, dedupKey)
}

// failExecution records a terminal outcome when retries are exhausted or a
// workflow cannot run. If cancellation is active, it finalizes as cancelled
// (carrying the failure) instead of moving cancelling to an illegal failed
// state.
func (e *Engine) failExecution(ctx context.Context, exec domain.Execution, cause error) error {
	now := e.cfg.Clock().UTC()
	eventType := domain.EventWorkflowFailed
	status := domain.StatusFailed
	var (
		payload json.RawMessage
		err     error
	)
	if exec.Status == domain.StatusCancelling {
		eventType = domain.EventWorkflowCancelled
		status = domain.StatusCancelled
		payload, err = domain.EncodePayload(domain.WorkflowCancelled{
			Reason: e.cancelReason(ctx, exec.ID),
			Error:  cause.Error(),
		})
	} else {
		payload, err = domain.EncodePayload(domain.WorkflowFailed{Error: cause.Error()})
	}
	if err != nil {
		return err
	}
	_, err = e.store.AppendEvents(ctx, store.AppendRequest{
		ExecutionID: exec.ID,
		ExpectedSeq: exec.CurrentSeq,
		Events: []domain.Event{{
			ExecutionID: exec.ID, Type: eventType,
			Payload: payload, CreatedAt: now,
		}},
		Projection: &store.ExecutionProjection{Status: status, Error: cause.Error()},
	})
	if errors.Is(err, domain.ErrConcurrentUpdate) {
		return nil
	}
	if err == nil {
		e.metrics.ExecutionFinished(exec.WorkflowName, string(status))
	}
	return err
}

// cancelReason returns the first recorded cancellation reason, or "" if
// history cannot be read. Recording the terminal failure matters more than
// preserving its reason.
func (e *Engine) cancelReason(ctx context.Context, id uuid.UUID) string {
	history, err := e.store.LoadEvents(ctx, id)
	if err != nil {
		return ""
	}
	for _, ev := range history {
		if ev.Type != domain.EventWorkflowCancelRequested {
			continue
		}
		p, err := domain.DecodePayload[domain.WorkflowCancelRequested](ev)
		if err == nil {
			return p.Reason
		}
	}
	return ""
}
