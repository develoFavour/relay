package sdk

import (
	"context"
	"encoding/json"
)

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
