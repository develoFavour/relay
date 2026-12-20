package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/develoFavour/relay/internal/store"
	"github.com/develoFavour/relay/internal/store/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// newTestStore connects to TEST_DATABASE_URL, applies migrations, and
// truncates the tables so each test starts clean. It skips when no
// database is available (unit-only runs).
func newTestStore(t testing.TB) *postgres.Store {
	t.Helper()

	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := pool.Exec(ctx, `truncate executions, api_keys, users, sessions cascade`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	return postgres.New(pool)
}

func newExecution(t testing.TB) (domain.Execution, []domain.Event) {
	t.Helper()

	now := time.Now().UTC().Truncate(time.Microsecond)
	exec := domain.Execution{
		ID:              uuid.New(),
		WorkflowName:    "test-workflow",
		WorkflowVersion: 1,
		Status:          domain.StatusPending,
		Input:           json.RawMessage(`{"x":1}`),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	payload, err := domain.EncodePayload(domain.ExecutionStarted{
		Workflow: "test-workflow", Version: 1, Input: exec.Input, StartedAt: now,
	})
	if err != nil {
		t.Fatalf("encode payload: %v", err)
	}
	events := []domain.Event{{
		ExecutionID: exec.ID, Type: domain.EventExecutionStarted, Payload: payload, CreatedAt: now,
	}}
	return exec, events
}

func TestCreateAndLoad(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	exec, events := newExecution(t)

	now := time.Now().UTC()
	task := domain.Task{
		ID: uuid.New(), ExecutionID: exec.ID, Kind: domain.TaskWorkflow,
		Status: domain.TaskPending, MaxAttempts: 5, CreatedAt: now,
		// VisibleAt intentionally zero: it must be claimable immediately.
	}
	if err := st.CreateExecution(ctx, exec, events, []domain.Task{task}); err != nil {
		t.Fatalf("create: %v", err)
	}

	got, err := st.GetExecution(ctx, exec.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.CurrentSeq != 1 || got.Status != domain.StatusPending {
		t.Fatalf("unexpected execution: %+v", got)
	}

	history, err := st.LoadEvents(ctx, exec.ID)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	if len(history) != 1 || history[0].Seq != 1 || history[0].Type != domain.EventExecutionStarted {
		t.Fatalf("unexpected history: %+v", history)
	}

	leased, err := st.ClaimTask(ctx, domain.TaskWorkflow, "w1", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if leased == nil || leased.ID != task.ID {
		t.Fatalf("unexpected claim: %+v", leased)
	}
	// The task is leased now: a second worker must get nothing.
	if second, err := st.ClaimTask(ctx, domain.TaskWorkflow, "w2", time.Minute); err != nil || second != nil {
		t.Fatalf("second claim = %+v, %v; want nil", second, err)
	}

	if err := st.CompleteTask(ctx, task.ID); err != nil {
		t.Fatalf("complete: %v", err)
	}
}

func TestAppendIsOptimistic(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	exec, events := newExecution(t)
	if err := st.CreateExecution(ctx, exec, events, nil); err != nil {
		t.Fatalf("create: %v", err)
	}

	payload, err := domain.EncodePayload(domain.ActivityScheduled{Name: "a"})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	newEvent := domain.Event{ExecutionID: exec.ID, Type: domain.EventActivityScheduled, Payload: payload, CreatedAt: time.Now()}

	seq, err := st.AppendEvents(ctx, store.AppendRequest{
		ExecutionID: exec.ID, ExpectedSeq: 1,
		Events:     []domain.Event{newEvent},
		Projection: &store.ExecutionProjection{Status: domain.StatusRunning},
	})
	if err != nil {
		t.Fatalf("first append: %v", err)
	}
	if seq != 2 {
		t.Fatalf("new seq = %d, want 2", seq)
	}

	// A stale writer with the old sequence must be rejected.
	_, err = st.AppendEvents(ctx, store.AppendRequest{
		ExecutionID: exec.ID, ExpectedSeq: 1,
		Events: []domain.Event{newEvent},
	})
	if !errors.Is(err, domain.ErrConcurrentUpdate) {
		t.Fatalf("stale append error = %v, want ErrConcurrentUpdate", err)
	}

	got, err := st.GetExecution(ctx, exec.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Status != domain.StatusRunning || got.CurrentSeq != 2 {
		t.Fatalf("unexpected execution: %+v", got)
	}

	history, err := st.LoadEvents(ctx, exec.ID)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	if len(history) != 2 || history[1].Seq != 2 {
		t.Fatalf("unexpected history: %+v", history)
	}
}

func TestAppendDeduplicatesByKey(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	exec, events := newExecution(t)
	if err := st.CreateExecution(ctx, exec, events, nil); err != nil {
		t.Fatalf("create: %v", err)
	}

	payload, err := domain.EncodePayload(domain.ActivityCompleted{Name: "a"})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	req := store.AppendRequest{
		ExecutionID: exec.ID,
		ExpectedSeq: 1,
		DedupKey:    "dedup-key-1",
		Events: []domain.Event{{
			ExecutionID: exec.ID, Type: domain.EventActivityCompleted,
			Payload: payload, CreatedAt: time.Now(),
		}},
	}
	if _, err := st.AppendEvents(ctx, req); err != nil {
		t.Fatalf("first append: %v", err)
	}

	// Same dedup key with a fresh sequence: only dedup can reject it.
	req.ExpectedSeq = 2
	if _, err := st.AppendEvents(ctx, req); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("second append error = %v, want ErrDuplicate", err)
	}

	history, err := st.LoadEvents(ctx, exec.ID)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("history has %d events, want 2 (start + one completion)", len(history))
	}
}

// The dedup ledger entry lives in the same transaction as the event append,
// so an optimistic conflict must not consume the key.
func TestAppendDedupRollsBackOnConflict(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	exec, events := newExecution(t)
	if err := st.CreateExecution(ctx, exec, events, nil); err != nil {
		t.Fatalf("create: %v", err)
	}

	payload, err := domain.EncodePayload(domain.ActivityCompleted{Name: "a"})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	req := store.AppendRequest{
		ExecutionID: exec.ID,
		ExpectedSeq: 0, // stale: current_seq is 1
		DedupKey:    "dedup-key-rollback",
		Events: []domain.Event{{
			ExecutionID: exec.ID, Type: domain.EventActivityCompleted,
			Payload: payload, CreatedAt: time.Now(),
		}},
	}
	if _, err := st.AppendEvents(ctx, req); !errors.Is(err, domain.ErrConcurrentUpdate) {
		t.Fatalf("stale append error = %v, want ErrConcurrentUpdate", err)
	}

	req.ExpectedSeq = 1
	if _, err := st.AppendEvents(ctx, req); err != nil {
		t.Fatalf("retry with the same key: %v", err)
	}
	req.ExpectedSeq = 2
	if _, err := st.AppendEvents(ctx, req); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("duplicate append error = %v, want ErrDuplicate", err)
	}

	history, err := st.LoadEvents(ctx, exec.ID)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("history has %d events, want 2", len(history))
	}
}

func TestEventsAfter(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	exec, events := newExecution(t)
	if err := st.CreateExecution(ctx, exec, events, nil); err != nil {
		t.Fatalf("create: %v", err)
	}
	// Append two more events.
	for i := range 2 {
		payload, err := domain.EncodePayload(domain.ActivityScheduled{Name: "a"})
		if err != nil {
			t.Fatalf("encode: %v", err)
		}
		_, err = st.AppendEvents(ctx, store.AppendRequest{
			ExecutionID: exec.ID,
			ExpectedSeq: int64(i + 1),
			Events: []domain.Event{{
				ExecutionID: exec.ID, Type: domain.EventActivityScheduled,
				Payload: payload, CreatedAt: time.Now(),
			}},
		})
		if err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}

	all, err := st.EventsAfter(ctx, exec.ID, 0, 100)
	if err != nil || len(all) != 3 {
		t.Fatalf("EventsAfter(0) = %d events, %v; want 3", len(all), err)
	}
	tail, err := st.EventsAfter(ctx, exec.ID, 1, 100)
	if err != nil || len(tail) != 2 || tail[0].Seq != 2 {
		t.Fatalf("EventsAfter(1) = %+v, %v; want 2 events starting at seq 2", tail, err)
	}
	page, err := st.EventsAfter(ctx, exec.ID, 0, 1)
	if err != nil || len(page) != 1 || page[0].Seq != 1 {
		t.Fatalf("EventsAfter(0, limit 1) = %+v, %v", page, err)
	}
}

func TestAuthStore(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)

	user := domain.User{ID: uuid.New(), Email: "a@b.c", PasswordHash: "hash", CreatedAt: now}
	if err := st.CreateUser(ctx, user); err != nil {
		t.Fatalf("create user: %v", err)
	}
	if err := st.CreateUser(ctx, user); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("duplicate user error = %v", err)
	}
	gotUser, err := st.GetUserByEmail(ctx, "a@b.c")
	if err != nil || gotUser.ID != user.ID {
		t.Fatalf("get user = %+v, %v", gotUser, err)
	}
	if _, err := st.GetUserByID(ctx, user.ID); err != nil {
		t.Fatalf("get user by id: %v", err)
	}
	if _, err := st.GetUserByEmail(ctx, "missing@b.c"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing user error = %v", err)
	}

	session := domain.Session{
		ID: uuid.New(), UserID: user.ID, TokenHash: "token-hash", UserAgent: "test",
		CreatedAt: now, LastSeenAt: now,
		ExpiresAt: now.Add(time.Hour), AbsoluteExpiresAt: now.Add(24 * time.Hour),
	}
	if err := st.CreateSession(ctx, session); err != nil {
		t.Fatalf("create session: %v", err)
	}
	gotSession, err := st.GetSessionByTokenHash(ctx, "token-hash")
	if err != nil || gotSession.ID != session.ID {
		t.Fatalf("get session = %+v, %v", gotSession, err)
	}

	newExpiry := now.Add(2 * time.Hour)
	if err := st.TouchSession(ctx, session.ID, newExpiry, now.Add(time.Minute)); err != nil {
		t.Fatalf("touch session: %v", err)
	}
	gotSession, err = st.GetSessionByTokenHash(ctx, "token-hash")
	if err != nil || !gotSession.ExpiresAt.Equal(newExpiry) {
		t.Fatalf("touched session = %+v, %v", gotSession, err)
	}

	if err := st.DeleteSession(ctx, session.ID); err != nil {
		t.Fatalf("delete session: %v", err)
	}
	if _, err := st.GetSessionByTokenHash(ctx, "token-hash"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("deleted session error = %v", err)
	}
}

func TestStats(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	exec, events := newExecution(t)
	now := time.Now().UTC()
	task := domain.Task{
		ID: uuid.New(), ExecutionID: exec.ID, Kind: domain.TaskWorkflow,
		Status: domain.TaskPending, MaxAttempts: 5, CreatedAt: now,
	}
	if err := st.CreateExecution(ctx, exec, events, []domain.Task{task}); err != nil {
		t.Fatalf("create: %v", err)
	}

	stats, err := st.Stats(ctx, nil)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.ExecutionsByStatus[string(domain.StatusPending)] != 1 {
		t.Fatalf("executions by status = %v, want one pending", stats.ExecutionsByStatus)
	}
	if stats.PendingTasksByKind[string(domain.TaskWorkflow)] != 1 {
		t.Fatalf("pending tasks = %v, want one workflow", stats.PendingTasksByKind)
	}
	if stats.LeasedTasks != 0 {
		t.Fatalf("leased = %d, want 0", stats.LeasedTasks)
	}

	if _, err := st.ClaimTask(ctx, domain.TaskWorkflow, "w1", time.Minute); err != nil {
		t.Fatalf("claim: %v", err)
	}
	stats, err = st.Stats(ctx, nil)
	if err != nil {
		t.Fatalf("stats after claim: %v", err)
	}
	if stats.LeasedTasks != 1 || len(stats.PendingTasksByKind) != 0 {
		t.Fatalf("stats after claim = %+v", stats)
	}
}

func TestPurgeFinishedTasks(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	exec, events := newExecution(t)
	old := time.Now().Add(-48 * time.Hour).UTC()

	finished := domain.Task{
		ID: uuid.New(), ExecutionID: exec.ID, Kind: domain.TaskWorkflow,
		Status: domain.TaskPending, MaxAttempts: 5, CreatedAt: old,
	}
	if err := st.CreateExecution(ctx, exec, events, []domain.Task{finished}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := st.CompleteTask(ctx, finished.ID); err != nil {
		t.Fatalf("complete: %v", err)
	}

	// Pending work must survive no matter how old it is.
	pending := domain.Task{
		ID: uuid.New(), ExecutionID: exec.ID, Kind: domain.TaskActivity,
		Status: domain.TaskPending, MaxAttempts: 5, CreatedAt: old,
	}
	if _, err := st.AppendEvents(ctx, store.AppendRequest{
		ExecutionID: exec.ID, ExpectedSeq: 1, Tasks: []domain.Task{pending},
	}); err != nil {
		t.Fatalf("append pending task: %v", err)
	}

	n, err := st.PurgeFinishedTasks(ctx, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatalf("purge: %v", err)
	}
	if n != 1 {
		t.Fatalf("purged %d tasks, want 1", n)
	}
}

func TestExtendLease(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	exec, events := newExecution(t)
	now := time.Now().UTC()
	task := domain.Task{
		ID: uuid.New(), ExecutionID: exec.ID, Kind: domain.TaskWorkflow,
		Status: domain.TaskPending, MaxAttempts: 5, CreatedAt: now,
	}
	if err := st.CreateExecution(ctx, exec, events, []domain.Task{task}); err != nil {
		t.Fatalf("create: %v", err)
	}

	// Claim with a lease that expires immediately, then extend it.
	claimed, err := st.ClaimTask(ctx, domain.TaskWorkflow, "w1", time.Millisecond)
	if err != nil || claimed == nil {
		t.Fatalf("claim: %v, %v", claimed, err)
	}
	ok, err := st.ExtendLease(ctx, claimed.ID, "w1", time.Hour)
	if err != nil || !ok {
		t.Fatalf("extend = %v, %v; want true", ok, err)
	}
	if n, err := st.RequeueExpired(ctx); err != nil || n != 0 {
		t.Fatalf("requeued %d, %v; want 0 (lease was extended)", n, err)
	}

	// Only the leasing worker can extend.
	if ok, err := st.ExtendLease(ctx, claimed.ID, "someone-else", time.Hour); err != nil || ok {
		t.Fatalf("extend by other worker = %v, %v; want false", ok, err)
	}
}

func TestRequeueExpiredLease(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	exec, events := newExecution(t)
	now := time.Now().UTC()
	task := domain.Task{
		ID: uuid.New(), ExecutionID: exec.ID, Kind: domain.TaskWorkflow,
		Status: domain.TaskPending, MaxAttempts: 5, CreatedAt: now,
	}
	if err := st.CreateExecution(ctx, exec, events, []domain.Task{task}); err != nil {
		t.Fatalf("create: %v", err)
	}

	// A negative lease expires immediately.
	claimed, err := st.ClaimTask(ctx, domain.TaskWorkflow, "w1", -time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if claimed == nil {
		t.Fatal("claim returned no task")
	}
	n, err := st.RequeueExpired(ctx)
	if err != nil {
		t.Fatalf("requeue: %v", err)
	}
	if n != 1 {
		t.Fatalf("requeued %d tasks, want 1", n)
	}
	again, err := st.ClaimTask(ctx, domain.TaskWorkflow, "w2", time.Minute)
	if err != nil || again == nil {
		t.Fatalf("re-claim = %+v, %v; want a task", again, err)
	}
}

// createExecutionAt inserts a bare execution with a caller-chosen ID, time
// and status so list ordering and cursor boundaries are deterministic.
func createExecutionAt(t *testing.T, st *postgres.Store, id uuid.UUID, createdAt time.Time, status domain.ExecutionStatus, idempotencyKey string) {
	t.Helper()
	exec := domain.Execution{
		ID:              id,
		WorkflowName:    "wf",
		WorkflowVersion: 1,
		Status:          status,
		Input:           json.RawMessage(`{}`),
		IdempotencyKey:  idempotencyKey,
		CreatedAt:       createdAt,
		UpdatedAt:       createdAt,
	}
	payload, err := domain.EncodePayload(domain.ExecutionStarted{
		Workflow: exec.WorkflowName, Version: exec.WorkflowVersion, Input: exec.Input, StartedAt: createdAt,
	})
	if err != nil {
		t.Fatalf("encode payload: %v", err)
	}
	events := []domain.Event{{
		ExecutionID: id, Type: domain.EventExecutionStarted, Payload: payload, CreatedAt: createdAt,
	}}
	if err := st.CreateExecution(context.Background(), exec, events, nil); err != nil {
		t.Fatalf("create execution %s: %v", id, err)
	}
}

func executionIDs(execs []domain.Execution) []uuid.UUID {
	ids := make([]uuid.UUID, len(execs))
	for i, e := range execs {
		ids[i] = e.ID
	}
	return ids
}

func TestListExecutionsFilterAndCursor(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()

	// Timestamps are rounded to microseconds because Postgres timestamptz
	// stores microsecond precision; two rows share a timestamp to exercise
	// the UUID tie-breaker.
	base := time.Date(2026, 1, 2, 3, 4, 5, 123456000, time.UTC)
	older := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	completedOld := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	failed := uuid.MustParse("00000000-0000-0000-0000-000000000003")
	tieLow := uuid.MustParse("00000000-0000-0000-0000-00000000000a")
	tieHigh := uuid.MustParse("00000000-0000-0000-0000-00000000000b")

	createExecutionAt(t, st, older, base.Add(-3*time.Minute), domain.StatusRunning, "")
	createExecutionAt(t, st, completedOld, base.Add(-2*time.Minute), domain.StatusCompleted, "")
	createExecutionAt(t, st, failed, base.Add(-time.Minute), domain.StatusFailed, "")
	createExecutionAt(t, st, tieLow, base, domain.StatusCompleted, "")
	createExecutionAt(t, st, tieHigh, base, domain.StatusCompleted, "")

	all, err := st.ListExecutions(ctx, store.ListExecutionsQuery{Limit: 10})
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	wantAll := []uuid.UUID{tieHigh, tieLow, failed, completedOld, older}
	if got := executionIDs(all); !equalIDs(got, wantAll) {
		t.Fatalf("all order = %v, want %v", got, wantAll)
	}

	completed, err := st.ListExecutions(ctx, store.ListExecutionsQuery{
		Status: domain.StatusCompleted, Limit: 2,
	})
	if err != nil {
		t.Fatalf("list completed page 1: %v", err)
	}
	wantPage1 := []uuid.UUID{tieHigh, tieLow}
	if got := executionIDs(completed); !equalIDs(got, wantPage1) {
		t.Fatalf("completed page 1 = %v, want %v", got, wantPage1)
	}

	last := completed[len(completed)-1]
	page2, err := st.ListExecutions(ctx, store.ListExecutionsQuery{
		Status:          domain.StatusCompleted,
		Limit:           2,
		CursorCreatedAt: last.CreatedAt,
		CursorID:        last.ID,
	})
	if err != nil {
		t.Fatalf("list completed page 2: %v", err)
	}
	wantPage2 := []uuid.UUID{completedOld}
	if got := executionIDs(page2); !equalIDs(got, wantPage2) {
		t.Fatalf("completed page 2 = %v, want %v", got, wantPage2)
	}

	// A status with no matches must return an empty slice, not nil, so the
	// API encodes {"data":[]} consistently with the memory adapter.
	empty, err := st.ListExecutions(ctx, store.ListExecutionsQuery{Status: domain.StatusPending, Limit: 10})
	if err != nil {
		t.Fatalf("list pending: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("empty filter result = %#v, want non-nil empty slice", empty)
	}
}

func equalIDs(a, b []uuid.UUID) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestCreateExecutionIdempotencyKey(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)
	const key = "retry-key"

	firstID := uuid.New()
	createExecutionAt(t, st, firstID, now, domain.StatusPending, key)

	got, err := st.GetExecutionByIdempotencyKey(ctx, key, uuid.Nil)
	if err != nil {
		t.Fatalf("get by idempotency key: %v", err)
	}
	if got.ID != firstID || got.IdempotencyKey != key {
		t.Fatalf("idempotent lookup = %+v, want id %s and key %q", got, firstID, key)
	}

	// Reusing a key with a different execution ID must be rejected by the
	// unique partial index, not overwrite the first execution.
	dup := domain.Execution{
		ID: uuid.New(), WorkflowName: "wf", WorkflowVersion: 1,
		Status: domain.StatusPending, Input: json.RawMessage(`{}`),
		IdempotencyKey: key, CreatedAt: now, UpdatedAt: now,
	}
	if err := st.CreateExecution(ctx, dup, nil, nil); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("duplicate idempotency key error = %v, want ErrDuplicate", err)
	}

	// Empty keys are not deduplicated: every start without a key is unique.
	createExecutionAt(t, st, uuid.New(), now, domain.StatusPending, "")
	createExecutionAt(t, st, uuid.New(), now, domain.StatusPending, "")

	if _, err := st.GetExecutionByIdempotencyKey(ctx, "missing-key", uuid.Nil); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing idempotency lookup error = %v, want ErrNotFound", err)
	}
}

func TestCreateExecutionIdempotencyKeyConcurrent(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	const (
		workers = 8
		key     = "concurrent-key"
	)
	now := time.Now().UTC().Truncate(time.Microsecond)

	start := make(chan struct{})
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			exec := domain.Execution{
				ID: uuid.New(), WorkflowName: "wf", WorkflowVersion: 1,
				Status: domain.StatusPending, Input: json.RawMessage(`{}`),
				IdempotencyKey: key, CreatedAt: now, UpdatedAt: now,
			}
			payload, err := domain.EncodePayload(domain.ExecutionStarted{
				Workflow: "wf", Version: 1, Input: exec.Input, StartedAt: now,
			})
			if err != nil {
				errs <- err
				return
			}
			event := domain.Event{
				ExecutionID: exec.ID, Type: domain.EventExecutionStarted, Payload: payload, CreatedAt: now,
			}
			errs <- st.CreateExecution(ctx, exec, []domain.Event{event}, nil)
		}()
	}
	close(start)
	wg.Wait()
	close(errs)

	succeeded, duplicated := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, domain.ErrDuplicate):
			duplicated++
		default:
			t.Fatalf("unexpected create error: %v", err)
		}
	}
	if succeeded != 1 || duplicated != workers-1 {
		t.Fatalf("concurrent creates: %d succeeded, %d duplicate; want 1 and %d", succeeded, duplicated, workers-1)
	}
	if _, err := st.GetExecutionByIdempotencyKey(ctx, key, uuid.Nil); err != nil {
		t.Fatalf("winning execution lookup: %v", err)
	}
}

func TestExecutionOwnershipIsolation(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)

	ownerA := domain.User{ID: uuid.New(), Email: "a@test.local", PasswordHash: "hash", CreatedAt: now}
	ownerB := domain.User{ID: uuid.New(), Email: "b@test.local", PasswordHash: "hash", CreatedAt: now}
	for _, u := range []domain.User{ownerA, ownerB} {
		if err := st.CreateUser(ctx, u); err != nil {
			t.Fatalf("create user %s: %v", u.Email, err)
		}
	}

	type seeded struct {
		id   uuid.UUID
		kind domain.TaskKind
	}
	mkExec := func(owner uuid.UUID, kind domain.TaskKind) seeded {
		t.Helper()
		exec, events := newExecution(t)
		exec.OwnerID = owner
		exec.IdempotencyKey = "shared-key"
		task := domain.Task{
			ID: uuid.New(), ExecutionID: exec.ID, Kind: kind,
			Status: domain.TaskPending, MaxAttempts: 5, CreatedAt: now,
		}
		if err := st.CreateExecution(ctx, exec, events, []domain.Task{task}); err != nil {
			t.Fatalf("create owned execution: %v", err)
		}
		return seeded{id: exec.ID, kind: kind}
	}
	a := mkExec(ownerA.ID, domain.TaskWorkflow)
	b := mkExec(ownerB.ID, domain.TaskActivity)
	operator := mkExec(uuid.Nil, domain.TaskWorkflow)

	gotA, err := st.GetExecution(ctx, a.id)
	if err != nil || gotA.OwnerID != ownerA.ID {
		t.Fatalf("owner A read = %v, %v; want owner %s", gotA.OwnerID, err, ownerA.ID)
	}
	for _, tc := range []struct {
		owner uuid.UUID
		want  uuid.UUID
	}{
		{ownerA.ID, a.id}, {ownerB.ID, b.id}, {uuid.Nil, operator.id},
	} {
		got, err := st.GetExecutionByIdempotencyKey(ctx, "shared-key", tc.owner)
		if err != nil || got.ID != tc.want {
			t.Fatalf("lookup owner %s = %v, %v; want %s", tc.owner, got.ID, err, tc.want)
		}
	}
	if _, err := st.GetExecutionByIdempotencyKey(ctx, "shared-key", uuid.New()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("lookup other owner error = %v, want ErrNotFound", err)
	}

	dup := domain.Execution{
		ID: uuid.New(), OwnerID: ownerA.ID, WorkflowName: "wf", WorkflowVersion: 1,
		Status: domain.StatusPending, Input: json.RawMessage(`{}`),
		IdempotencyKey: "shared-key", CreatedAt: now, UpdatedAt: now,
	}
	if err := st.CreateExecution(ctx, dup, nil, nil); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("duplicate owner key error = %v, want ErrDuplicate", err)
	}

	list := func(owner *uuid.UUID) []domain.Execution {
		t.Helper()
		got, err := st.ListExecutions(ctx, store.ListExecutionsQuery{OwnerID: owner, Limit: 10})
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		return got
	}
	if page := list(&ownerA.ID); !equalIDs(executionIDs(page), []uuid.UUID{a.id}) {
		t.Fatalf("owner A list = %v, want [%s]", executionIDs(page), a.id)
	}
	if page := list(&ownerB.ID); !equalIDs(executionIDs(page), []uuid.UUID{b.id}) {
		t.Fatalf("owner B list = %v, want [%s]", executionIDs(page), b.id)
	}
	if page := list(nil); len(page) != 3 {
		t.Fatalf("global list length = %d, want 3", len(page))
	}

	statsA, err := st.Stats(ctx, &ownerA.ID)
	if err != nil {
		t.Fatalf("stats A: %v", err)
	}
	if statsA.ExecutionsByStatus[string(domain.StatusPending)] != 1 ||
		statsA.PendingTasksByKind[string(domain.TaskWorkflow)] != 1 ||
		len(statsA.PendingTasksByKind) != 1 {
		t.Fatalf("owner A stats = %+v", statsA)
	}
	statsB, err := st.Stats(ctx, &ownerB.ID)
	if err != nil {
		t.Fatalf("stats B: %v", err)
	}
	if statsB.ExecutionsByStatus[string(domain.StatusPending)] != 1 ||
		statsB.PendingTasksByKind[string(domain.TaskActivity)] != 1 ||
		len(statsB.PendingTasksByKind) != 1 {
		t.Fatalf("owner B stats = %+v", statsB)
	}
	statsAll, err := st.Stats(ctx, nil)
	if err != nil {
		t.Fatalf("stats all: %v", err)
	}
	if statsAll.ExecutionsByStatus[string(domain.StatusPending)] != 3 ||
		statsAll.PendingTasksByKind[string(domain.TaskWorkflow)] != 2 ||
		statsAll.PendingTasksByKind[string(domain.TaskActivity)] != 1 {
		t.Fatalf("global stats = %+v", statsAll)
	}
}

func TestDeleteExpiredSessions(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)

	user := domain.User{ID: uuid.New(), Email: "purge@test.local", PasswordHash: "hash", CreatedAt: now}
	if err := st.CreateUser(ctx, user); err != nil {
		t.Fatalf("create user: %v", err)
	}
	makeSession := func(hash string, expiresAt, absoluteExpiresAt time.Time) {
		t.Helper()
		err := st.CreateSession(ctx, domain.Session{
			ID: uuid.New(), UserID: user.ID, TokenHash: hash, UserAgent: "test",
			CreatedAt: now, LastSeenAt: now, ExpiresAt: expiresAt, AbsoluteExpiresAt: absoluteExpiresAt,
		})
		if err != nil {
			t.Fatalf("create session %s: %v", hash, err)
		}
	}
	makeSession("expired-idle", now.Add(-time.Minute), now.Add(time.Hour))
	makeSession("expired-absolute", now.Add(time.Hour), now.Add(-time.Minute))
	makeSession("active", now.Add(time.Hour), now.Add(24*time.Hour))

	n, err := st.DeleteExpiredSessions(ctx, now)
	if err != nil {
		t.Fatalf("delete expired sessions: %v", err)
	}
	if n != 2 {
		t.Fatalf("deleted %d sessions, want 2", n)
	}
	for _, hash := range []string{"expired-idle", "expired-absolute"} {
		if _, err := st.GetSessionByTokenHash(ctx, hash); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("session %q lookup error = %v, want ErrNotFound", hash, err)
		}
	}
	if _, err := st.GetSessionByTokenHash(ctx, "active"); err != nil {
		t.Fatalf("active session was removed: %v", err)
	}
}

func TestAPIKeyPersistence(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)

	user := domain.User{ID: uuid.New(), Email: "keys@test.local", PasswordHash: "hash", CreatedAt: now}
	if err := st.CreateUser(ctx, user); err != nil {
		t.Fatalf("create user: %v", err)
	}
	other := domain.User{ID: uuid.New(), Email: "other-keys@test.local", PasswordHash: "hash", CreatedAt: now}
	if err := st.CreateUser(ctx, other); err != nil {
		t.Fatalf("create other user: %v", err)
	}

	first := domain.APIKey{
		ID: uuid.New(), UserID: user.ID, Name: "first", Prefix: "relay_ak_abcdefgh",
		KeyHash: "hash-one", CreatedAt: now, ExpiresAt: now.Add(24 * time.Hour),
	}
	if err := st.CreateAPIKey(ctx, first); err != nil {
		t.Fatalf("create key: %v", err)
	}
	dup := first
	dup.ID = uuid.New()
	if err := st.CreateAPIKey(ctx, dup); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("duplicate hash error = %v, want ErrDuplicate", err)
	}
	second := domain.APIKey{
		ID: uuid.New(), UserID: user.ID, Name: "second", Prefix: "relay_ak_12345678",
		KeyHash: "hash-two", CreatedAt: now.Add(time.Second), ExpiresAt: now.Add(48 * time.Hour),
	}
	if err := st.CreateAPIKey(ctx, second); err != nil {
		t.Fatalf("create second key: %v", err)
	}
	if err := st.CreateAPIKey(ctx, domain.APIKey{
		ID: uuid.New(), UserID: other.ID, Name: "other", Prefix: "relay_ak_otherpre",
		KeyHash: "hash-other", CreatedAt: now, ExpiresAt: now.Add(24 * time.Hour),
	}); err != nil {
		t.Fatalf("create other key: %v", err)
	}

	got, err := st.GetAPIKeyByHash(ctx, "hash-one")
	if err != nil || got.ID != first.ID || got.UserID != user.ID || got.LastUsedAt != nil {
		t.Fatalf("get by hash = %+v, %v", got, err)
	}
	if _, err := st.GetAPIKeyByHash(ctx, "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing hash error = %v, want ErrNotFound", err)
	}

	if err := st.TouchAPIKey(ctx, first.ID, now.Add(time.Minute)); err != nil {
		t.Fatalf("touch key: %v", err)
	}
	got, err = st.GetAPIKeyByHash(ctx, "hash-one")
	if err != nil || got.LastUsedAt == nil || !got.LastUsedAt.Equal(now.Add(time.Minute)) {
		t.Fatalf("touched key = %+v, %v, want last used at now+1m", got, err)
	}
	if err := st.TouchAPIKey(ctx, uuid.New(), now); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("touch missing key error = %v, want ErrNotFound", err)
	}

	listed, err := st.ListAPIKeysByUser(ctx, user.ID)
	if err != nil {
		t.Fatalf("list keys: %v", err)
	}
	if len(listed) != 2 || listed[0].ID != second.ID || listed[1].ID != first.ID {
		t.Fatalf("listed keys = %+v, want newest first", listed)
	}
	if listed[1].LastUsedAt == nil || !listed[1].LastUsedAt.Equal(now.Add(time.Minute)) {
		t.Fatalf("listed last used = %v, want now+1m", listed[1].LastUsedAt)
	}

	if err := st.DeleteAPIKey(ctx, first.ID, other.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("foreign delete error = %v, want ErrNotFound", err)
	}
	if _, err := st.GetAPIKeyByHash(ctx, "hash-one"); err != nil {
		t.Fatalf("foreign delete removed the key: %v", err)
	}
	if err := st.DeleteAPIKey(ctx, first.ID, user.ID); err != nil {
		t.Fatalf("delete key: %v", err)
	}
	if _, err := st.GetAPIKeyByHash(ctx, "hash-one"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("deleted key error = %v, want ErrNotFound", err)
	}

	// Expired keys are purged by deadline; active ones survive. The first
	// key was already revoked above, so only the other account's expired
	// key remains to be purged.
	n, err := st.DeleteExpiredAPIKeys(ctx, now.Add(36*time.Hour))
	if err != nil {
		t.Fatalf("delete expired keys: %v", err)
	}
	if n != 1 {
		t.Fatalf("deleted %d expired keys, want 1", n)
	}
	if _, err := st.GetAPIKeyByHash(ctx, "hash-two"); err != nil {
		t.Fatalf("unexpired key was removed: %v", err)
	}
	if _, err := st.GetAPIKeyByHash(ctx, "hash-other"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expired other key error = %v, want ErrNotFound", err)
	}
}
