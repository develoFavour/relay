package domain

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// EventType identifies a fact that happened during an execution.
type EventType string

const (
	EventExecutionStarted        EventType = "ExecutionStarted"
	EventActivityScheduled       EventType = "ActivityScheduled"
	EventActivityCompleted       EventType = "ActivityCompleted"
	EventActivityFailed          EventType = "ActivityFailed"
	EventTimerStarted            EventType = "TimerStarted"
	EventTimerFired              EventType = "TimerFired"
	EventSignalReceived          EventType = "SignalReceived"
	EventWorkflowCompleted       EventType = "WorkflowCompleted"
	EventWorkflowFailed          EventType = "WorkflowFailed"
	EventWorkflowCancelRequested EventType = "WorkflowCancelRequested"
	EventWorkflowCancelled       EventType = "WorkflowCancelled"
)

// Event is one immutable entry in an execution's history.
// Seq is contiguous per execution, starting at 1.
type Event struct {
	ExecutionID uuid.UUID
	Seq         int64
	Type        EventType
	Payload     json.RawMessage
	CreatedAt   time.Time
}

// ExecutionStarted records everything replay needs to bootstrap a run.
type ExecutionStarted struct {
	Workflow  string          `json:"workflow"`
	Version   int             `json:"version"`
	Input     json.RawMessage `json:"input"`
	StartedAt time.Time       `json:"startedAt"`
}

// ActivityScheduled records a decision to run a side effect.
type ActivityScheduled struct {
	Name           string          `json:"name"`
	Input          json.RawMessage `json:"input"`
	IdempotencyKey string          `json:"idempotencyKey"`
	// Compensation marks undo steps run by a saga rollback.
	Compensation bool `json:"compensation,omitempty"`
}

// ActivityCompleted records the durable result of a side effect.
type ActivityCompleted struct {
	Name   string          `json:"name"`
	Result json.RawMessage `json:"result"`
}

// ActivityFailed records a permanent side-effect failure.
type ActivityFailed struct {
	Name  string `json:"name"`
	Error string `json:"error"`
}

// TimerStarted records a durable sleep.
type TimerStarted struct {
	DurationNs int64     `json:"durationNs"`
	FireAt     time.Time `json:"fireAt"`
}

// TimerFired records that a durable sleep elapsed.
type TimerFired struct {
	FiredAt time.Time `json:"firedAt"`
}

// SignalReceived records an external event delivered to a workflow.
type SignalReceived struct {
	Name    string          `json:"name"`
	Payload json.RawMessage `json:"payload"`
}

// WorkflowCompleted records the final result of a workflow.
type WorkflowCompleted struct {
	Result json.RawMessage `json:"result"`
}

// WorkflowFailed records a workflow that ended in error.
type WorkflowFailed struct {
	Error string `json:"error"`
}

// WorkflowCancelRequested asks a workflow to stop; it is not terminal.
type WorkflowCancelRequested struct {
	Reason string `json:"reason"`
}

// WorkflowCancelled records that an execution was stopped by request,
// after any compensation ran.
type WorkflowCancelled struct {
	Reason string `json:"reason"`
	// Error carries the workflow error that ended the unwind, if any.
	Error string `json:"error,omitempty"`
}

// EncodePayload marshals a typed payload for storage on an Event.
func EncodePayload(v any) (json.RawMessage, error) {
	payload, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("encode event payload: %w", err)
	}
	return payload, nil
}

// DecodePayload unmarshals an Event's payload into T.
func DecodePayload[T any](e Event) (T, error) {
	var v T
	if err := json.Unmarshal(e.Payload, &v); err != nil {
		return v, fmt.Errorf("decode %s payload (seq %d): %w", e.Type, e.Seq, err)
	}
	return v, nil
}
