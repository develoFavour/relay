// Package chaos injects controlled failures and latency into activity
// execution for resilience demos and tests. It is disabled unless the
// server is configured with CHAOS_ENABLED.
package chaos

import (
	"context"
	"errors"
	"sync"
	"time"
)

// ErrInjected is returned when chaos deliberately fails an activity attempt.
// The worker treats it like any transient error and retries with backoff.
var ErrInjected = errors.New("chaos: injected activity failure")

// Snapshot is the chaos configuration as seen by API clients.
type Snapshot struct {
	// FailActivities is how many upcoming activity attempts fail.
	FailActivities int `json:"failActivities"`
	// ActivityDelayMs delays each upcoming activity attempt.
	ActivityDelayMs int64 `json:"activityDelayMs"`
}

// Controller is a concurrency-safe chaos configuration.
type Controller struct {
	mu             sync.Mutex
	failActivities int
	activityDelay  time.Duration
}

// New returns a disabled controller.
func New() *Controller { return &Controller{} }

// Set replaces the configuration. Negative values are clamped to zero.
func (c *Controller) Set(s Snapshot) {
	fail := max(s.FailActivities, 0)
	delay := time.Duration(max(s.ActivityDelayMs, 0)) * time.Millisecond

	c.mu.Lock()
	defer c.mu.Unlock()
	c.failActivities = fail
	c.activityDelay = delay
}

// Snapshot returns the current configuration.
func (c *Controller) Snapshot() Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return Snapshot{
		FailActivities:  c.failActivities,
		ActivityDelayMs: c.activityDelay.Milliseconds(),
	}
}

// BeforeActivity applies the configured latency and consumes one injected
// failure, if any. It returns ErrInjected to fail the attempt.
func (c *Controller) BeforeActivity(ctx context.Context) error {
	c.mu.Lock()
	delay := c.activityDelay
	fail := false
	if c.failActivities > 0 {
		c.failActivities--
		fail = true
	}
	c.mu.Unlock()

	if delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
	if fail {
		return ErrInjected
	}
	return nil
}
