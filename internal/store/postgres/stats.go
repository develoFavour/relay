package postgres

import (
	"context"
	"fmt"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/google/uuid"
)

// Stats aggregates execution and queue counts for the dashboard. With a
// non-nil ownerID only that account's executions and their tasks count.
func (s *Store) Stats(ctx context.Context, ownerID *uuid.UUID) (domain.Stats, error) {
	stats := domain.Stats{
		ExecutionsByStatus: make(map[string]int64),
		PendingTasksByKind: make(map[string]int64),
	}

	var (
		statusQuery  = `select status, count(*) from executions group by status`
		pendingQuery = `select t.kind, count(*) from tasks t where t.status = 'pending' group by t.kind`
		leasedQuery  = `select count(*) from tasks where status = 'leased'`
		args         []any
	)
	if ownerID != nil {
		args = []any{*ownerID}
		statusQuery = `select status, count(*) from executions where owner_id = $1 group by status`
		pendingQuery = `select t.kind, count(*)
			from tasks t join executions e on e.id = t.execution_id
			where t.status = 'pending' and e.owner_id = $1
			group by t.kind`
		leasedQuery = `select count(*)
			from tasks t join executions e on e.id = t.execution_id
			where t.status = 'leased' and e.owner_id = $1`
	}

	if err := s.countInto(ctx, statusQuery, stats.ExecutionsByStatus, args...); err != nil {
		return stats, err
	}
	if err := s.countInto(ctx, pendingQuery, stats.PendingTasksByKind, args...); err != nil {
		return stats, err
	}
	if err := s.pool.QueryRow(ctx, leasedQuery, args...).Scan(&stats.LeasedTasks); err != nil {
		return stats, fmt.Errorf("count leased tasks: %w", err)
	}
	return stats, nil
}

// countInto runs a "label, count" query into a map.
func (s *Store) countInto(ctx context.Context, query string, out map[string]int64, args ...any) error {
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("aggregate: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			label string
			n     int64
		)
		if err := rows.Scan(&label, &n); err != nil {
			return fmt.Errorf("scan aggregate: %w", err)
		}
		out[label] = n
	}
	return rows.Err()
}
