package sdk

import (
	"errors"
	"fmt"
)

// Saga records reversible steps and rolls them back in reverse order when
// the workflow fails. Rollback functions are ordinary workflow code: the
// activities they call are durable, retried, and replayed like any other.
//
//	func Booking(ctx *sdk.Context) (result any, err error) {
//		saga := sdk.NewSaga(ctx)
//		defer func() { err = saga.Compensate(err) }()
//		...
//	}
type Saga struct {
	ctx   *Context
	undos []func() error
}

// NewSaga starts a saga bound to a workflow context.
func NewSaga(ctx *Context) *Saga {
	return &Saga{ctx: ctx}
}

// OnRollback registers the undo step for the step that just succeeded.
// Undo steps run in reverse registration order.
func (s *Saga) OnRollback(fn func() error) {
	if fn != nil {
		s.undos = append(s.undos, fn)
	}
}

// Compensate runs the registered undo steps in reverse order when err is
// non-nil, then returns err joined with any compensation errors. Activities
// invoked from undo steps are tagged as compensation in the event log.
func (s *Saga) Compensate(err error) error {
	if err == nil || len(s.undos) == 0 {
		return err
	}

	s.ctx.compensating = true
	defer func() { s.ctx.compensating = false }()

	errs := make([]error, 0, len(s.undos)+1)
	errs = append(errs, err)
	for i := len(s.undos) - 1; i >= 0; i-- {
		if cerr := s.undos[i](); cerr != nil {
			errs = append(errs, fmt.Errorf("compensate step %d: %w", i, cerr))
		}
	}
	return errors.Join(errs...)
}
