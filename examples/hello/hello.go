// Package hello is the Week 1 example workflow: one activity that
// renders a greeting. It exists to prove the whole loop end to end.
package hello

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/develoFavour/relay/internal/engine"
	"github.com/develoFavour/relay/sdk"
)

const (
	// WorkflowName is the registered workflow name.
	WorkflowName = "hello"
	// WorkflowVersion is the registered workflow version.
	WorkflowVersion = 1
	// GreetActivity is the registered activity name.
	GreetActivity = "hello.greet"
)

// Request is the workflow input.
type Request struct {
	Name string `json:"name"`
}

// Greeting is the workflow output.
type Greeting struct {
	Message string `json:"message"`
}

// Workflow asks the greet activity to build a message.
func Workflow(ctx *sdk.Context, input json.RawMessage) (any, error) {
	var req Request
	if len(input) > 0 {
		if err := json.Unmarshal(input, &req); err != nil {
			return nil, fmt.Errorf("decode workflow input: %w", err)
		}
	}
	if req.Name == "" {
		req.Name = "world"
	}

	var out Greeting
	if err := ctx.Activity(GreetActivity, req).Get(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// Greet is the side effect: it renders the message.
func Greet(_ context.Context, in sdk.ActivityInput) (any, error) {
	var req Request
	if err := json.Unmarshal(in.Payload, &req); err != nil {
		return nil, fmt.Errorf("decode activity input: %w", err)
	}
	key := in.IdempotencyKey
	if len(key) > 8 {
		key = key[:8] + "…"
	}
	return Greeting{Message: fmt.Sprintf("Hello, %s! (idempotency key %s)", req.Name, key)}, nil
}

// Register wires the example into a registry.
func Register(reg *engine.Registry) error {
	if err := reg.RegisterWorkflow(WorkflowName, WorkflowVersion, Workflow); err != nil {
		return err
	}
	return reg.RegisterActivity(GreetActivity, Greet)
}
