package sdk

import (
	"errors"
	"reflect"
	"testing"
)

func TestSagaCompensatesInReverse(t *testing.T) {
	t.Parallel()

	exec := &fakeExecutor{}
	ctx := NewContext(exec)
	saga := NewSaga(ctx)

	var order []string
	saga.OnRollback(func() error {
		_ = ctx.Activity("undo-a", nil).Get(nil)
		order = append(order, "a")
		return nil
	})
	saga.OnRollback(func() error {
		_ = ctx.Activity("undo-b", nil).Get(nil)
		order = append(order, "b")
		return nil
	})

	// Without an error nothing is compensated.
	if err := saga.Compensate(nil); err != nil {
		t.Fatalf("Compensate(nil) = %v, want nil", err)
	}
	if len(order) != 0 || len(exec.activities) != 0 {
		t.Fatalf("compensated without an error: order=%v activities=%v", order, exec.activities)
	}

	boom := errors.New("boom")
	err := saga.Compensate(boom)
	if !errors.Is(err, boom) {
		t.Fatalf("Compensate error = %v, want to wrap boom", err)
	}
	if want := []string{"b", "a"}; !reflect.DeepEqual(order, want) {
		t.Fatalf("rollback order = %v, want %v", order, want)
	}
	// Activities run from undo steps are tagged as compensation.
	if want := []bool{true, true}; !reflect.DeepEqual(exec.compensation, want) {
		t.Fatalf("compensation flags = %v, want %v", exec.compensation, want)
	}
	// The compensation scope is closed afterwards.
	if ctx.compensating {
		t.Fatal("context still marked as compensating")
	}
}

func TestSagaCollectsCompensationErrors(t *testing.T) {
	t.Parallel()

	ctx := NewContext(&fakeExecutor{})
	saga := NewSaga(ctx)

	boom := errors.New("boom")
	undoErr := errors.New("undo failed")
	saga.OnRollback(func() error { return undoErr })

	err := saga.Compensate(boom)
	if !errors.Is(err, boom) {
		t.Fatalf("error does not wrap the workflow error: %v", err)
	}
	if !errors.Is(err, undoErr) {
		t.Fatalf("error does not wrap the compensation error: %v", err)
	}
}
