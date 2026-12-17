package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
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
func newTestStore(t *testing.T) *postgres.Store {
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
	if _, err := pool.Exec(ctx, `truncate executions, users, sessions cascade`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	return postgres.New(pool)
}

func newExecution(t *testing.T) (domain.Execution, []domain.Event) {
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

	stats, err := st.Stats(ctx)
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
	stats, err = st.Stats(ctx)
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
