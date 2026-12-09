package engine

import "encoding/json"

// command is a decision produced by replaying a workflow. Commands are
// converted to events by the engine; they are never persisted directly.
type command interface {
	isCommand()
}

// scheduleActivity asks for a side effect to run.
type scheduleActivity struct {
	name           string
	input          json.RawMessage
	idempotencyKey string
}

// completeWorkflow records the workflow's final result.
type completeWorkflow struct {
	result json.RawMessage
}

// failWorkflow records that the workflow ended in error.
type failWorkflow struct {
	err error
}

func (scheduleActivity) isCommand() {}
func (completeWorkflow) isCommand() {}
func (failWorkflow) isCommand()     {}
