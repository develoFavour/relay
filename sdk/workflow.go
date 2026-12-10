package sdk

import (
	"context"
	"encoding/json"
	"errors"
)

// ErrCancelled is returned by WaitForSignal when the execution was
// cancelled. Returning it from a workflow unwinds through any deferred
// Saga.Compensate before the engine finalizes the cancellation.
var ErrCancelled = errors.New("workflow cancelled")

// WorkflowFunc is the signature of a registered workflow.
// input is the raw JSON the execution was started with.
type WorkflowFunc func(ctx *Context, input json.RawMessage) (any, error)

// ActivityInput is what an activity implementation receives.
// IdempotencyKey is stable across retries of the same logical step:
// activities with external side effects must use it to deduplicate.
type ActivityInput struct {
	Payload        json.RawMessage
	IdempotencyKey string
}

// ActivityFunc is the signature of a registered activity.
type ActivityFunc func(ctx context.Context, in ActivityInput) (any, error)
