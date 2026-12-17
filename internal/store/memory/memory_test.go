package memory

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/develoFavour/relay/internal/store"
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

// A conflicting append must roll back the dedup reservation just like the
// Postgres transaction does, otherwise the retry would be mistaken for a
// duplicate and the activity outcome would be lost.
func TestAppendDedupRollsBackOnConflict(t *testing.T) {
	t.Parallel()

	st := New()
	ctx := context.Background()
	exec := domain.Execution{
		ID:              uuid.New(),
		WorkflowName:    "wf",
		WorkflowVersion: 1,
		Status:          domain.StatusPending,
		CreatedAt:       time.Now(),
		UpdatedAt:       time.Now(),
	}
	if err := st.CreateExecution(ctx, exec, nil, nil); err != nil {
		t.Fatalf("create: %v", err)
	}

	event := domain.Event{
		ExecutionID: exec.ID,
		Type:        domain.EventActivityCompleted,
		Payload:     []byte(`{"name":"a"}`),
		CreatedAt:   time.Now(),
	}
	if _, err := st.AppendEvents(ctx, store.AppendRequest{
		ExecutionID: exec.ID, ExpectedSeq: 1, DedupKey: "key-1", Events: []domain.Event{event},
	}); !errors.Is(err, domain.ErrConcurrentUpdate) {
		t.Fatalf("stale append error = %v, want ErrConcurrentUpdate", err)
	}

	// The same key must still be accepted by the winning writer.
	if _, err := st.AppendEvents(ctx, store.AppendRequest{
		ExecutionID: exec.ID, ExpectedSeq: 0, DedupKey: "key-1", Events: []domain.Event{event},
	}); err != nil {
		t.Fatalf("retry with the same key: %v", err)
	}
	// Now it really is a duplicate.
	if _, err := st.AppendEvents(ctx, store.AppendRequest{
		ExecutionID: exec.ID, ExpectedSeq: 1, DedupKey: "key-1", Events: []domain.Event{event},
	}); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("duplicate append error = %v, want ErrDuplicate", err)
	}

	events, err := st.LoadEvents(ctx, exec.ID)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("history has %d events, want 1", len(events))
	}
}
