package sdk

import (
	"encoding/json"
	"fmt"
)

// ActivityFuture is the handle to a scheduled side effect.
type ActivityFuture struct {
	name   string
	result json.RawMessage
	err    error
}

// Name is the registered activity name.
func (f *ActivityFuture) Name() string { return f.name }

// Get decodes the activity result into out. A nil out discards the result.
func (f *ActivityFuture) Get(out any) error {
	if f.err != nil {
		return f.err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(f.result, out); err != nil {
		return fmt.Errorf("decode result of activity %q: %w", f.name, err)
	}
	return nil
}

// marshalInput normalizes activity input: pre-encoded JSON passes through,
// everything else is marshalled.
func marshalInput(input any) (json.RawMessage, error) {
	switch v := input.(type) {
	case nil:
		return nil, nil
	case json.RawMessage:
		return v, nil
	default:
		payload, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("encode activity input: %w", err)
		}
		return payload, nil
	}
}
