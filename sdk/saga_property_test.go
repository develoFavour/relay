package sdk

import (
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"slices"
	"testing"
)

// TestSagaReverseOrderProperty generates sagas of random length with a random
// failure pattern for the compensation steps. For every combination it
// requires: rollback in exact reverse registration order, every step attempted
// exactly once even after failures, the original error wrapped, every failing
// undo error wrapped, and the compensation scope closed afterwards.
func TestSagaReverseOrderProperty(t *testing.T) {
	t.Parallel()

	for seed := range 120 {
		rng := rand.New(rand.NewSource(int64(seed) + 1))
		n := rng.Intn(12)

		exec := &fakeExecutor{}
		ctx := NewContext(exec)
		saga := NewSaga(ctx)

		order := make([]int, 0, n)
		undoErrs := make([]error, n)

		for i := range n {
			i := i
			if rng.Intn(3) == 0 {
				undoErrs[i] = fmt.Errorf("undo %d failed", i)
			}
			saga.OnRollback(func() error {
				if err := ctx.Activity(fmt.Sprintf("undo-%d", i), nil).Get(nil); err != nil {
					return err
				}
				order = append(order, i)
				return undoErrs[i]
			})
		}

		boom := errors.New("boom")
		err := saga.Compensate(boom)

		// Reverse registration order: n-1 down to 0.
		reversed := make([]int, 0, n)
		for i := n - 1; i >= 0; i-- {
			reversed = append(reversed, i)
		}
		if !reflect.DeepEqual(order, reversed) {
			t.Fatalf("seed %d (n=%d): rollback order = %v, want %v", seed, n, order, reversed)
		}

		if !errors.Is(err, boom) {
			t.Fatalf("seed %d (n=%d): error %v does not wrap the workflow error", seed, n, err)
		}
		for i, undoErr := range undoErrs {
			if undoErr == nil {
				continue
			}
			if !errors.Is(err, undoErr) {
				t.Fatalf("seed %d (n=%d): error %v does not wrap undo error %d", seed, n, err, i)
			}
		}

		// Every undo step ran its activity tagged as compensation.
		wantActivities := make([]string, 0, n)
		for i := n - 1; i >= 0; i-- {
			wantActivities = append(wantActivities, fmt.Sprintf("undo-%d", i))
		}
		if !slices.Equal(exec.activities, wantActivities) {
			t.Fatalf("seed %d (n=%d): activities = %v, want %v", seed, n, exec.activities, wantActivities)
		}
		for i, flag := range exec.compensation {
			if !flag {
				t.Fatalf("seed %d (n=%d): activity %d not tagged as compensation", seed, n, i)
			}
		}
		if ctx.compensating {
			t.Fatalf("seed %d (n=%d): compensation scope left open", seed, n)
		}
	}
}

// TestSagaNilErrorProperty requires a successful workflow to run no
// compensation at all, for any number of registered steps.
func TestSagaNilErrorProperty(t *testing.T) {
	t.Parallel()

	for n := range 10 {
		exec := &fakeExecutor{}
		ctx := NewContext(exec)
		saga := NewSaga(ctx)
		for i := range n {
			saga.OnRollback(func() error {
				_ = ctx.Activity("undo", nil).Get(nil)
				return errors.New("should not run")
			})
			_ = i
		}
		if err := saga.Compensate(nil); err != nil {
			t.Fatalf("n=%d: Compensate(nil) = %v, want nil", n, err)
		}
		if len(exec.activities) != 0 {
			t.Fatalf("n=%d: ran %d undo activities for a successful workflow", n, len(exec.activities))
		}
		if ctx.compensating {
			t.Fatalf("n=%d: context marked compensating after a no-op", n)
		}
	}
}
