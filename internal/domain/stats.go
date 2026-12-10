package domain

// Stats is a point-in-time summary of executions and the task queue.
// It backs the dashboard's overview strip.
type Stats struct {
	// ExecutionsByStatus counts executions per status string.
	ExecutionsByStatus map[string]int64 `json:"executionsByStatus"`
	// PendingTasksByKind counts ready tasks per task kind.
	PendingTasksByKind map[string]int64 `json:"pendingTasksByKind"`
	// LeasedTasks counts tasks currently being processed.
	LeasedTasks int64 `json:"leasedTasks"`
}
