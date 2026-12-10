package engine

import (
	"encoding/json"
	"time"
)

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
	compensation   bool
}

// startTimer asks for a durable sleep.
type startTimer struct {
	duration time.Duration
	index    int // position in the execution's timer sequence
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
func (startTimer) isCommand()       {}
func (completeWorkflow) isCommand() {}
func (failWorkflow) isCommand()     {}

// decision is the outcome of one replay: the commands to apply plus the
// cancellation state observed in history.
type decision struct {
	commands  []command
	cancelled bool
	reason    string
}
