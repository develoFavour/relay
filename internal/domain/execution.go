// Package domain holds Relay's core entities and state rules.
// It depends on nothing but the standard library and uuid.
package domain

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// ExecutionStatus is the lifecycle state of one workflow execution.
type ExecutionStatus string

const (
	StatusPending      ExecutionStatus = "pending"
	StatusRunning      ExecutionStatus = "running"
	StatusWaiting      ExecutionStatus = "waiting"
	StatusCompensating ExecutionStatus = "compensating"
	StatusCancelling   ExecutionStatus = "cancelling"
	StatusCompleted    ExecutionStatus = "completed"
	StatusFailed       ExecutionStatus = "failed"
	StatusCancelled    ExecutionStatus = "cancelled"
)

// Terminal reports whether the execution can no longer make progress.
func (s ExecutionStatus) Terminal() bool {
	switch s {
	case StatusCompleted, StatusFailed, StatusCancelled:
		return true
	default:
		return false
	}
}

// CanTransitionTo reports whether s may legally move to next.
// The rules are explicit so illegal states fail loudly instead of silently.
func (s ExecutionStatus) CanTransitionTo(next ExecutionStatus) bool {
	if s == next {
		return true
	}
	switch s {
	case StatusPending:
		return next == StatusRunning || next == StatusCancelling || next == StatusCancelled
	case StatusRunning:
		return next == StatusWaiting || next == StatusCompensating ||
			next == StatusCancelling || next == StatusCompleted ||
			next == StatusFailed || next == StatusCancelled
	case StatusWaiting:
		return next == StatusRunning || next == StatusCancelling || next == StatusCancelled
	case StatusCompensating:
		return next == StatusFailed || next == StatusCompleted ||
			next == StatusCancelling || next == StatusCancelled
	case StatusCancelling:
		// Compensation may still run before the execution is cancelled.
		return next == StatusCompensating || next == StatusCancelled
	default:
		return false // terminal states never move
	}
}

// Execution is the projected state of one workflow run.
// The event history is the source of truth; this row is a cache of it.
type Execution struct {
	ID              uuid.UUID
	WorkflowName    string
	WorkflowVersion int
	Status          ExecutionStatus
	Input           json.RawMessage
	Output          json.RawMessage
	Error           string
	CurrentSeq      int64
	CreatedAt       time.Time
	UpdatedAt       time.Time
}
