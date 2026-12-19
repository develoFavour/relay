package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/develoFavour/relay/internal/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// inTx runs fn inside a transaction, rolling back on any error.
func (s *Store) inTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

// executionColumns is the shared projection for execution reads. The
// coalesce keeps nullable owner_id scannable as a zero UUID (unowned).
const executionColumns = `id, workflow_name, workflow_version, status, input, output, error,
	coalesce(owner_id, '00000000-0000-0000-0000-000000000000'::uuid) as owner_id,
	idempotency_key, current_seq, created_at, updated_at`

// CreateExecution atomically inserts an execution, its initial events,
// and its initial tasks.
func (s *Store) CreateExecution(ctx context.Context, exec domain.Execution, events []domain.Event, tasks []domain.Task) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		input := exec.Input
		if len(input) == 0 {
			input = []byte("{}")
		}
		var idempKey *string
		if exec.IdempotencyKey != "" {
			idempKey = &exec.IdempotencyKey
		}
		var ownerID any
		if exec.OwnerID != uuid.Nil {
			ownerID = exec.OwnerID
		}
		if _, err := tx.Exec(ctx, `
			insert into executions (id, owner_id, workflow_name, workflow_version, status, input, idempotency_key, created_at, updated_at)
			values ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			exec.ID, ownerID, exec.WorkflowName, exec.WorkflowVersion, string(exec.Status),
			[]byte(input), idempKey, exec.CreatedAt, exec.UpdatedAt,
		); err != nil {
			if isUniqueViolation(err) {
				return domain.ErrDuplicate
			}
			return fmt.Errorf("insert execution: %w", err)
		}

		if err := insertEvents(ctx, tx, exec.ID, 1, events); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`update executions set current_seq = $2 where id = $1`, exec.ID, int64(len(events)),
		); err != nil {
			return fmt.Errorf("set initial sequence: %w", err)
		}
		return insertTasks(ctx, tx, tasks)
	})
}

// GetExecution loads one projected execution.
func (s *Store) GetExecution(ctx context.Context, id uuid.UUID) (domain.Execution, error) {
	return scanExecution(s.pool.QueryRow(ctx, `
		select `+executionColumns+`
		from executions where id = $1`, id))
}

// GetExecutionByIdempotencyKey loads an execution by its creation
// idempotency key within a single owner scope. A zero ownerID matches
// unowned (operator/API-token) executions.
func (s *Store) GetExecutionByIdempotencyKey(ctx context.Context, key string, ownerID uuid.UUID) (domain.Execution, error) {
	var owner any
	if ownerID != uuid.Nil {
		owner = ownerID
	}
	return scanExecution(s.pool.QueryRow(ctx, `
		select `+executionColumns+`
		from executions
		where idempotency_key = $1 and owner_id is not distinct from $2`, key, owner))
}

func scanExecution(row rowScanner) (domain.Execution, error) {
	var (
		exec     domain.Execution
		status   string
		input    []byte
		output   []byte
		idempKey *string
	)
	err := row.Scan(&exec.ID, &exec.WorkflowName, &exec.WorkflowVersion, &status,
		&input, &output, &exec.Error, &exec.OwnerID, &idempKey, &exec.CurrentSeq,
		&exec.CreatedAt, &exec.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return exec, domain.ErrNotFound
	}
	if err != nil {
		return exec, fmt.Errorf("get execution: %w", err)
	}
	exec.Status = domain.ExecutionStatus(status)
	exec.Input = input
	if output != nil {
		exec.Output = output
	}
	if idempKey != nil {
		exec.IdempotencyKey = *idempKey
	}
	return exec, nil
}

// ListExecutions returns executions matching q, newest first.
func (s *Store) ListExecutions(ctx context.Context, q store.ListExecutionsQuery) ([]domain.Execution, error) {
	limit := q.Limit
	if limit <= 0 || limit > 201 {
		limit = 50
	}

	var (
		args  []any
		conds []string
	)
	if q.OwnerID != nil {
		args = append(args, *q.OwnerID)
		conds = append(conds, fmt.Sprintf("owner_id = $%d", len(args)))
	}
	if q.Status != "" {
		args = append(args, string(q.Status))
		conds = append(conds, fmt.Sprintf("status = $%d", len(args)))
	}
	if !q.CursorCreatedAt.IsZero() && q.CursorID != uuid.Nil {
		args = append(args, q.CursorCreatedAt, q.CursorID)
		conds = append(conds, fmt.Sprintf("(created_at, id) < ($%d, $%d)", len(args)-1, len(args)))
	}
	args = append(args, limit)
	query := `select ` + executionColumns + ` from executions`
	if len(conds) > 0 {
		query += " where " + strings.Join(conds, " and ")
	}
	query += fmt.Sprintf(" order by created_at desc, id desc limit $%d", len(args))

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list executions: %w", err)
	}
	defer rows.Close()

	out := make([]domain.Execution, 0)
	for rows.Next() {
		exec, err := scanExecution(rows)
		if err != nil {
			return nil, fmt.Errorf("scan execution: %w", err)
		}
		out = append(out, exec)
	}
	return out, rows.Err()
}

// LoadEvents returns the full event history ordered by sequence.
func (s *Store) LoadEvents(ctx context.Context, id uuid.UUID) ([]domain.Event, error) {
	rows, err := s.pool.Query(ctx, `
		select execution_id, seq, type, payload, created_at
		from events where execution_id = $1 order by seq`, id)
	if err != nil {
		return nil, fmt.Errorf("load events: %w", err)
	}
	defer rows.Close()

	var events []domain.Event
	for rows.Next() {
		var (
			e       domain.Event
			typ     string
			payload []byte
		)
		if err := rows.Scan(&e.ExecutionID, &e.Seq, &typ, &payload, &e.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan event: %w", err)
		}
		e.Type = domain.EventType(typ)
		e.Payload = payload
		events = append(events, e)
	}
	return events, rows.Err()
}

// EventsAfter returns events past afterSeq, ordered, up to limit.
func (s *Store) EventsAfter(ctx context.Context, id uuid.UUID, afterSeq int64, limit int) ([]domain.Event, error) {
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	rows, err := s.pool.Query(ctx, `
		select execution_id, seq, type, payload, created_at
		from events
		where execution_id = $1 and seq > $2
		order by seq
		limit $3`, id, afterSeq, limit)
	if err != nil {
		return nil, fmt.Errorf("events after %d: %w", afterSeq, err)
	}
	defer rows.Close()

	var events []domain.Event
	for rows.Next() {
		var (
			e       domain.Event
			typ     string
			payload []byte
		)
		if err := rows.Scan(&e.ExecutionID, &e.Seq, &typ, &payload, &e.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan event: %w", err)
		}
		e.Type = domain.EventType(typ)
		e.Payload = payload
		events = append(events, e)
	}
	return events, rows.Err()
}

// AppendEvents appends events and tasks and updates the projection in
// one transaction, guarded by an optimistic sequence check.
func (s *Store) AppendEvents(ctx context.Context, req store.AppendRequest) (int64, error) {
	var newSeq int64
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		// Claim the activity outcome first: a duplicate must not advance
		// the sequence or append a second completion event.
		if req.DedupKey != "" {
			tag, err := tx.Exec(ctx, `
				insert into activity_results (idempotency_key, execution_id)
				values ($1, $2)
				on conflict do nothing`, req.DedupKey, req.ExecutionID)
			if err != nil {
				return fmt.Errorf("record activity result: %w", err)
			}
			if tag.RowsAffected() == 0 {
				return domain.ErrDuplicate
			}
		}

		err := tx.QueryRow(ctx, `
			update executions
			set current_seq = current_seq + $2, updated_at = now()
			where id = $1 and current_seq = $3
			returning current_seq`,
			req.ExecutionID, int64(len(req.Events)), req.ExpectedSeq,
		).Scan(&newSeq)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrConcurrentUpdate
		}
		if err != nil {
			return fmt.Errorf("advance sequence: %w", err)
		}

		start := newSeq - int64(len(req.Events)) + 1
		if err := insertEvents(ctx, tx, req.ExecutionID, start, req.Events); err != nil {
			return err
		}

		if p := req.Projection; p != nil {
			if _, err := tx.Exec(ctx, `
				update executions
				set status = $2,
				    output = coalesce($3, output),
				    error = case when $4 = '' then error else $4 end,
				    updated_at = now()
				where id = $1`,
				req.ExecutionID, string(p.Status), nullableJSON(p.Output), p.Error,
			); err != nil {
				return fmt.Errorf("update projection: %w", err)
			}
		}
		return insertTasks(ctx, tx, req.Tasks)
	})
	if err != nil {
		return 0, err
	}
	return newSeq, nil
}

// insertEvents writes events starting at seq start.
func insertEvents(ctx context.Context, tx pgx.Tx, executionID uuid.UUID, start int64, events []domain.Event) error {
	for i, e := range events {
		payload := e.Payload
		if len(payload) == 0 {
			payload = []byte("{}")
		}
		if _, err := tx.Exec(ctx, `
			insert into events (execution_id, seq, type, payload, created_at)
			values ($1, $2, $3, $4, $5)`,
			executionID, start+int64(i), string(e.Type), []byte(payload), e.CreatedAt,
		); err != nil {
			return fmt.Errorf("insert event %d: %w", start+int64(i), err)
		}
	}
	return nil
}

// insertTasks writes queued tasks.
func insertTasks(ctx context.Context, tx pgx.Tx, tasks []domain.Task) error {
	for _, t := range tasks {
		payload := t.Payload
		if len(payload) == 0 {
			payload = []byte("{}")
		}
		status := t.Status
		if status == "" {
			status = domain.TaskPending
		}
		// A zero visibility time means "ready now". Let Postgres decide
		// what now is so the queue never depends on app/db clock agreement.
		var visibleAt any
		if !t.VisibleAt.IsZero() {
			visibleAt = t.VisibleAt
		}
		if _, err := tx.Exec(ctx, `
			insert into tasks (id, execution_id, kind, name, payload, status, visible_at,
			                   attempt, max_attempts, idempotency_key, created_at)
			values ($1, $2, $3, $4, $5, $6, coalesce($7, now()), $8, $9, $10, $11)`,
			t.ID, t.ExecutionID, string(t.Kind), t.Name, []byte(payload), string(status),
			visibleAt, t.Attempt, t.MaxAttempts, nullString(t.IdempotencyKey), t.CreatedAt,
		); err != nil {
			return fmt.Errorf("insert task %s: %w", t.ID, err)
		}
	}
	return nil
}

func nullableJSON(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	return []byte(raw)
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
