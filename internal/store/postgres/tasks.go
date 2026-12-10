package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ClaimTask leases the oldest ready task of kind, or returns nil when the
// queue is empty. SKIP LOCKED makes concurrent claimers non-blocking.
func (s *Store) ClaimTask(ctx context.Context, kind domain.TaskKind, workerID string, lease time.Duration) (*domain.Task, error) {
	row := s.pool.QueryRow(ctx, `
		with ready as (
			select id from tasks
			where status = 'pending' and kind = $1 and visible_at <= now()
			order by visible_at
			for update skip locked
			limit 1
		)
		update tasks t
		set status = 'leased',
		    locked_by = $2,
		    locked_until = now() + ($3 * interval '1 microsecond'),
		    attempt = t.attempt + 1
		from ready
		where t.id = ready.id
		returning t.id, t.execution_id, t.kind, t.name, t.payload, t.status,
		          t.visible_at, t.locked_by, t.locked_until, t.attempt,
		          t.max_attempts, t.idempotency_key, t.created_at`,
		string(kind), workerID, lease.Microseconds())

	task, err := scanTask(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("claim task: %w", err)
	}
	return task, nil
}

// ExtendLease renews a lease if the task is still leased by workerID.
// The deadline is computed by the database clock, so it is immune to
// app/db clock skew.
func (s *Store) ExtendLease(ctx context.Context, id uuid.UUID, workerID string, lease time.Duration) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		update tasks
		set locked_until = now() + ($3 * interval '1 microsecond')
		where id = $1 and status = 'leased' and locked_by = $2`,
		id, workerID, lease.Microseconds())
	if err != nil {
		return false, fmt.Errorf("extend lease: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// CompleteTask marks a leased task done.
func (s *Store) CompleteTask(ctx context.Context, id uuid.UUID) error {
	if _, err := s.pool.Exec(ctx, `update tasks set status = 'done' where id = $1`, id); err != nil {
		return fmt.Errorf("complete task: %w", err)
	}
	return nil
}

// ReleaseTask returns a leased task to the queue, or marks it failed when
// final is set. Retry visibility is computed from the database clock.
func (s *Store) ReleaseTask(ctx context.Context, id uuid.UUID, retryAfter time.Duration, final bool) error {
	status := domain.TaskPending
	if final {
		status = domain.TaskFailed
	}
	if _, err := s.pool.Exec(ctx, `
		update tasks
		set status = $2,
		    visible_at = now() + ($3 * interval '1 microsecond'),
		    locked_by = null, locked_until = null
		where id = $1`, id, string(status), retryAfter.Microseconds(),
	); err != nil {
		return fmt.Errorf("release task: %w", err)
	}
	return nil
}

// RequeueExpired returns tasks whose lease expired (their worker died) to
// the queue.
func (s *Store) RequeueExpired(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		update tasks
		set status = 'pending', locked_by = null, locked_until = null, visible_at = now()
		where status = 'leased' and locked_until < now()`)
	if err != nil {
		return 0, fmt.Errorf("requeue expired tasks: %w", err)
	}
	return tag.RowsAffected(), nil
}

// PurgeFinishedTasks deletes completed or failed tasks older than the
// cutoff so the queue table does not grow without bound.
func (s *Store) PurgeFinishedTasks(ctx context.Context, before time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		delete from tasks
		where status in ('done', 'failed') and created_at < $1`, before)
	if err != nil {
		return 0, fmt.Errorf("purge finished tasks: %w", err)
	}
	return tag.RowsAffected(), nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanTask(row rowScanner) (*domain.Task, error) {
	var (
		t           domain.Task
		kind        string
		status      string
		payload     []byte
		lockedBy    *string
		lockedUntil *time.Time
		key         *string
	)
	if err := row.Scan(&t.ID, &t.ExecutionID, &kind, &t.Name, &payload, &status,
		&t.VisibleAt, &lockedBy, &lockedUntil, &t.Attempt, &t.MaxAttempts, &key, &t.CreatedAt); err != nil {
		return nil, err
	}
	t.Kind = domain.TaskKind(kind)
	t.Status = domain.TaskStatus(status)
	t.Payload = payload
	if lockedBy != nil {
		t.LockedBy = *lockedBy
	}
	if lockedUntil != nil {
		t.LockedUntil = *lockedUntil
	}
	if key != nil {
		t.IdempotencyKey = *key
	}
	return &t, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
