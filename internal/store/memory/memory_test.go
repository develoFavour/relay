package memory

import (
	"context"
	"testing"
	"time"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/google/uuid"
)

func TestPurgeFinishedTasks(t *testing.T) {
	t.Parallel()

	st := New()
	ctx := context.Background()
	old := time.Now().Add(-48 * time.Hour)

	exec := domain.Execution{
		ID:              uuid.New(),
		WorkflowName:    "wf",
		WorkflowVersion: 1,
		Status:          domain.StatusPending,
		CreatedAt:       old,
		UpdatedAt:       old,
	}
	finished := domain.Task{
		ID: uuid.New(), ExecutionID: exec.ID, Kind: domain.TaskWorkflow,
		Status: domain.TaskPending, MaxAttempts: 5, CreatedAt: old,
	}
	pending := domain.Task{
		ID: uuid.New(), ExecutionID: exec.ID, Kind: domain.TaskActivity,
		Status: domain.TaskPending, MaxAttempts: 5, CreatedAt: old,
	}
	if err := st.CreateExecution(ctx, exec, nil, []domain.Task{finished, pending}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := st.CompleteTask(ctx, finished.ID); err != nil {
		t.Fatalf("complete: %v", err)
	}

	n, err := st.PurgeFinishedTasks(ctx, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatalf("purge: %v", err)
	}
	if n != 1 {
		t.Fatalf("purged %d tasks, want 1", n)
	}
}
