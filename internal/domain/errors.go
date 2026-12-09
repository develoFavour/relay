package domain

import "errors"

// Sentinel errors shared across layers. Callers match with errors.Is.
var (
	// ErrNotFound means the requested entity does not exist.
	ErrNotFound = errors.New("not found")
	// ErrConcurrentUpdate means another writer advanced the execution first.
	ErrConcurrentUpdate = errors.New("concurrent update")
	// ErrInvalid means the caller supplied an invalid request.
	ErrInvalid = errors.New("invalid request")
	// ErrDuplicate means a unique constraint (e.g. idempotency key) was hit.
	ErrDuplicate = errors.New("duplicate")
	// ErrCorruptHistory means the event log is inconsistent with itself.
	ErrCorruptHistory = errors.New("corrupt event history")
)
