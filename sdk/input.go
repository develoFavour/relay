package sdk

import (
	"encoding/json"
	"fmt"
)

// Decode unmarshals a workflow input into T. Empty input yields the zero
// value, so workflows can be started without a payload.
func Decode[T any](input json.RawMessage) (T, error) {
	var v T
	if len(input) == 0 {
		return v, nil
	}
	if err := json.Unmarshal(input, &v); err != nil {
		return v, fmt.Errorf("decode workflow input: %w", err)
	}
	return v, nil
}
