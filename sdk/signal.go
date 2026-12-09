package sdk

import (
	"encoding/json"
	"fmt"
)

// SignalFuture is the handle to a signal wait.
type SignalFuture struct {
	name    string
	payload json.RawMessage
	err     error
}

// Name is the signal name.
func (f *SignalFuture) Name() string { return f.name }

// Get decodes the signal payload into out. A nil out discards it.
func (f *SignalFuture) Get(out any) error {
	if f.err != nil {
		return f.err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(f.payload, out); err != nil {
		return fmt.Errorf("decode signal %q payload: %w", f.name, err)
	}
	return nil
}
