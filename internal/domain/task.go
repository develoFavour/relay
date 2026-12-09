package domain

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// TaskKind is the type of unit work a worker can claim.
type TaskKind string

const (
	// TaskWorkflow is a replay decision task.
	TaskWorkflow TaskKind = "workflow"
	// TaskActivity is a side-effect execution task.
	TaskActivity TaskKind = "activity"
	// TaskTimer is a delayed task that fires a durable timer.
	TaskTimer TaskKind = "timer"
)

// TaskStatus is the queue lifecycle of a task.
type TaskStatus string

const (
	TaskPending TaskStatus = "pending"
	TaskLeased  TaskStatus = "leased"
	TaskDone    TaskStatus = "done"
	TaskFailed  TaskStatus = "failed"
)

// Task is a durable unit of work stored in the database.
type Task struct {
	ID             uuid.UUID
	ExecutionID    uuid.UUID
	Kind           TaskKind
	Name           string
	Payload        json.RawMessage
	Status         TaskStatus
	VisibleAt      time.Time
	LockedBy       string
	LockedUntil    time.Time
	Attempt        int
	MaxAttempts    int
	IdempotencyKey string
	CreatedAt      time.Time
}

// ActivityTaskPayload is the durable description of a side effect.
type ActivityTaskPayload struct {
	Name           string          `json:"name"`
	Input          json.RawMessage `json:"input"`
	IdempotencyKey string          `json:"idempotencyKey"`
}
