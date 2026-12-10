package chaos

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestBeforeActivityConsumesInjectedFailures(t *testing.T) {
	t.Parallel()

	c := New()
	c.Set(Snapshot{FailActivities: 2})

	for i := range 2 {
		if err := c.BeforeActivity(context.Background()); !errors.Is(err, ErrInjected) {
			t.Fatalf("attempt %d: error = %v, want ErrInjected", i+1, err)
		}
	}
	if err := c.BeforeActivity(context.Background()); err != nil {
		t.Fatalf("attempt after the budget: %v", err)
	}
	if got := c.Snapshot().FailActivities; got != 0 {
		t.Fatalf("remaining failures = %d, want 0", got)
	}
}

func TestBeforeActivityDelayHonoursContext(t *testing.T) {
	t.Parallel()

	c := New()
	c.Set(Snapshot{ActivityDelayMs: 5000})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	start := time.Now()
	err := c.BeforeActivity(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("delay ignored the context (waited %s)", elapsed)
	}
}
