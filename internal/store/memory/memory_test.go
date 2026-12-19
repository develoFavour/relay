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

func TestListExecutionsFilterAndCursor(t *testing.T) {
	t.Parallel()

	st := New()
	ctx := context.Background()
	base := time.Date(2026, 1, 2, 3, 4, 5, 123456000, time.UTC)

	tieLow := uuid.MustParse("00000000-0000-0000-0000-00000000000a")
	tieHigh := uuid.MustParse("00000000-0000-0000-0000-00000000000b")
	rows := []struct {
		id     uuid.UUID
		at     time.Time
		status domain.ExecutionStatus
	}{
		{uuid.MustParse("00000000-0000-0000-0000-000000000001"), base.Add(-3 * time.Minute), domain.StatusRunning},
		{uuid.MustParse("00000000-0000-0000-0000-000000000002"), base.Add(-2 * time.Minute), domain.StatusCompleted},
		{uuid.MustParse("00000000-0000-0000-0000-000000000003"), base.Add(-time.Minute), domain.StatusFailed},
		{tieLow, base, domain.StatusCompleted},
		{tieHigh, base, domain.StatusCompleted},
	}
	for _, row := range rows {
		exec := domain.Execution{
			ID: row.id, WorkflowName: "wf", WorkflowVersion: 1, Status: row.status,
			Input: []byte(`{}`), CreatedAt: row.at, UpdatedAt: row.at,
		}
		if err := st.CreateExecution(ctx, exec, nil, nil); err != nil {
			t.Fatalf("create %s: %v", row.id, err)
		}
	}

	ids := func(execs []domain.Execution) []uuid.UUID {
		out := make([]uuid.UUID, len(execs))
		for i, e := range execs {
			out[i] = e.ID
		}
		return out
	}

	all, err := st.ListExecutions(ctx, store.ListExecutionsQuery{Limit: 10})
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	wantAll := []uuid.UUID{tieHigh, tieLow, rows[2].id, rows[1].id, rows[0].id}
	if got := ids(all); len(got) != len(wantAll) {
		t.Fatalf("all = %v, want %v", got, wantAll)
	}
	for i := range wantAll {
		if all[i].ID != wantAll[i] {
			t.Fatalf("all[%d] = %s, want %s", i, all[i].ID, wantAll[i])
		}
	}

	page1, err := st.ListExecutions(ctx, store.ListExecutionsQuery{
		Status: domain.StatusCompleted, Limit: 2,
	})
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}
	if got := ids(page1); len(got) != 2 || got[0] != tieHigh || got[1] != tieLow {
		t.Fatalf("page 1 = %v, want [%s %s]", got, tieHigh, tieLow)
	}

	last := page1[len(page1)-1]
	page2, err := st.ListExecutions(ctx, store.ListExecutionsQuery{
		Status:          domain.StatusCompleted,
		Limit:           2,
		CursorCreatedAt: last.CreatedAt,
		CursorID:        last.ID,
	})
	if err != nil {
		t.Fatalf("page 2: %v", err)
	}
	if got := ids(page2); len(got) != 1 || got[0] != rows[1].id {
		t.Fatalf("page 2 = %v, want [%s]", got, rows[1].id)
	}

	empty, err := st.ListExecutions(ctx, store.ListExecutionsQuery{Status: domain.StatusPending, Limit: 10})
	if err != nil {
		t.Fatalf("empty filter: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("empty filter = %#v, want non-nil empty slice", empty)
	}
}

func TestExecutionIdempotencyKey(t *testing.T) {
	t.Parallel()

	st := New()
	ctx := context.Background()
	now := time.Now().UTC()
	exec := domain.Execution{
		ID: uuid.New(), WorkflowName: "wf", WorkflowVersion: 1, Status: domain.StatusPending,
		Input: []byte(`{}`), IdempotencyKey: "retry-key", CreatedAt: now, UpdatedAt: now,
	}
	if err := st.CreateExecution(ctx, exec, nil, nil); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := st.GetExecutionByIdempotencyKey(ctx, "retry-key")
	if err != nil || got.ID != exec.ID {
		t.Fatalf("lookup = %+v, %v; want id %s", got, err, exec.ID)
	}

	dup := exec
	dup.ID = uuid.New()
	if err := st.CreateExecution(ctx, dup, nil, nil); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("duplicate key error = %v, want ErrDuplicate", err)
	}

	// Empty keys are not deduplicated.
	for range 2 {
		noKey := exec
		noKey.ID = uuid.New()
		noKey.IdempotencyKey = ""
		if err := st.CreateExecution(ctx, noKey, nil, nil); err != nil {
			t.Fatalf("create without key: %v", err)
		}
	}
	if _, err := st.GetExecutionByIdempotencyKey(ctx, "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing key error = %v, want ErrNotFound", err)
	}
}
