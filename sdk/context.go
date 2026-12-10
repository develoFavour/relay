// Package sdk is the public authoring surface for Relay workflows
// and activities. Workflow authors import this package; the engine
// implements its Executor interface.
package sdk

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"time"

	"github.com/google/uuid"
)

// Executor is the engine-provided runtime behind a workflow Context.
// It is implemented by the engine, never by workflow authors.
type Executor interface {
	// Now returns a deterministic clock value that is identical on replay.
	Now() time.Time
	// Rand returns a deterministic random source, reseeded per execution.
	Rand() *rand.Rand
	// NewUUID returns a deterministic UUID for this replay position.
	NewUUID() uuid.UUID
	// Activity schedules a side effect, or returns its recorded result
	// when replaying history. compensation marks saga undo steps.
	Activity(name string, input json.RawMessage, compensation bool) (json.RawMessage, error)
	// Sleep durably pauses the workflow for d.
	Sleep(d time.Duration) error
	// Signal waits for a named external signal and returns its payload.
	Signal(name string) (json.RawMessage, error)
	// Cancelled reports whether a cancellation was requested.
	Cancelled() bool
}

// Context is handed to a workflow on every (re)play. It is the only
// engine surface a workflow should depend on, which keeps workflow code
// deterministic and testable.
type Context struct {
	exec         Executor
	compensating bool
}

// NewContext wraps an Executor for a workflow run.
func NewContext(exec Executor) *Context {
	return &Context{exec: exec}
}

// Now returns the deterministic workflow clock.
func (c *Context) Now() time.Time { return c.exec.Now() }

// Rand returns the deterministic random source.
func (c *Context) Rand() *rand.Rand { return c.exec.Rand() }

// UUID returns a deterministic UUID for this replay position.
func (c *Context) UUID() uuid.UUID { return c.exec.NewUUID() }

// Activity schedules a side-effecting step and returns a future for its
// result. On replay, the recorded result is returned without re-executing.
func (c *Context) Activity(name string, input any) *ActivityFuture {
	f := &ActivityFuture{name: name}
	payload, err := marshalInput(input)
	if err != nil {
		f.err = err
		return f
	}
	f.result, f.err = c.exec.Activity(name, payload, c.compensating)
	return f
}

// Cancelled reports whether a cancellation was requested. A signal wait
// then returns ErrCancelled instead of blocking, so a deferred
// Saga.Compensate can clean up; workflows can also poll this between steps.
func (c *Context) Cancelled() bool { return c.exec.Cancelled() }

// Sleep durably pauses the workflow. The wait survives restarts because it
// is recorded as an event and scheduled as a delayed task.
func (c *Context) Sleep(d time.Duration) error {
	if d < 0 {
		return fmt.Errorf("sleep duration must not be negative: %s", d)
	}
	return c.exec.Sleep(d)
}

// WaitForSignal returns a future for a named external signal. A signal sent
// before the workflow waits is not lost: it is consumed when reached.
func (c *Context) WaitForSignal(name string) *SignalFuture {
	payload, err := c.exec.Signal(name)
	return &SignalFuture{name: name, payload: payload, err: err}
}
