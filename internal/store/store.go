// Package store defines Relay's persistence port. The engine and
// workers depend on this interface; Postgres is the production adapter
// and the memory package is used by tests.
package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/google/uuid"
)

// Store is the persistence contract required by the engine and workers.
type Store interface {
	// CreateExecution atomically inserts an execution with its initial
	// events and tasks. It returns domain.ErrDuplicate when the
	// execution ID already exists.
	CreateExecution(ctx context.Context, exec domain.Execution, events []domain.Event, tasks []domain.Task) error
	// GetExecution loads the projected execution row.
	GetExecution(ctx context.Context, id uuid.UUID) (domain.Execution, error)
	// GetExecutionByIdempotencyKey loads an execution by its creation
	// idempotency key within one owner scope. A zero ownerID selects
	// unowned (operator/API-token) executions; keys are isolated per owner.
	GetExecutionByIdempotencyKey(ctx context.Context, key string, ownerID uuid.UUID) (domain.Execution, error)
	// ListExecutions returns executions matching q, newest first.
	ListExecutions(ctx context.Context, q ListExecutionsQuery) ([]domain.Execution, error)
	// LoadEvents returns the full history ordered by sequence.
	LoadEvents(ctx context.Context, id uuid.UUID) ([]domain.Event, error)
	// EventsAfter returns up to limit events with seq > afterSeq, ordered.
	// It is the primitive behind tailing (SSE) and incremental reads.
	EventsAfter(ctx context.Context, id uuid.UUID, afterSeq int64, limit int) ([]domain.Event, error)
	// AppendEvents atomically appends events/tasks and updates the
	// projection. It returns domain.ErrConcurrentUpdate when another
	// writer advanced the execution past req.ExpectedSeq.
	AppendEvents(ctx context.Context, req AppendRequest) (int64, error)

	// ClaimTask leases the oldest ready task of kind, or returns nil.
	ClaimTask(ctx context.Context, kind domain.TaskKind, workerID string, lease time.Duration) (*domain.Task, error)
	// ExtendLease renews a lease if the task is still leased by workerID.
	// It returns false when the lease was lost (expired and requeued).
	ExtendLease(ctx context.Context, id uuid.UUID, workerID string, lease time.Duration) (bool, error)
	// CompleteTask marks a leased task done.
	CompleteTask(ctx context.Context, id uuid.UUID) error
	// ReleaseTask returns a leased task to the queue (or fails it) and
	// keeps it invisible for retryAfter.
	ReleaseTask(ctx context.Context, id uuid.UUID, retryAfter time.Duration, final bool) error
	// RequeueExpired returns leased tasks whose lease expired to the queue.
	RequeueExpired(ctx context.Context) (int64, error)
	// PurgeFinishedTasks deletes done/failed tasks created before the
	// cutoff and returns how many rows were removed. The event log is the
	// source of truth; task rows are only queue state.
	PurgeFinishedTasks(ctx context.Context, before time.Time) (int64, error)

	// Ping checks database reachability.
	Ping(ctx context.Context) error
	// Stats returns aggregate execution and queue counts. A nil ownerID
	// returns global counts; otherwise only that owner's executions and
	// their tasks are counted.
	Stats(ctx context.Context, ownerID *uuid.UUID) (domain.Stats, error)
}

// AppendRequest is one atomic write to an execution's history.
type AppendRequest struct {
	ExecutionID uuid.UUID
	// ExpectedSeq rejects the append when another writer advanced the
	// execution first. It guards workflow decisions against stale replays.
	ExpectedSeq int64
	Events      []domain.Event
	Tasks       []domain.Task
	// DedupKey, when set, makes the append idempotent: if an activity
	// outcome was already recorded for this key, nothing is written and
	// domain.ErrDuplicate is returned.
	DedupKey string
	// Projection optionally updates the cached execution row in the
	// same transaction.
	Projection *ExecutionProjection
}

// ExecutionProjection is a partial update of the execution cache.
type ExecutionProjection struct {
	Status domain.ExecutionStatus
	Output json.RawMessage
	Error  string
}

// ListExecutionsQuery filters and paginates executions (newest first).
type ListExecutionsQuery struct {
	Status domain.ExecutionStatus
	// OwnerID restricts the page to one account's executions when set.
	// Nil lists every owner (operator/API-token scope).
	OwnerID         *uuid.UUID
	Limit           int
	CursorCreatedAt time.Time
	CursorID        uuid.UUID
}
