package postgres

import (
	"context"
	"fmt"

	"github.com/develoFavour/relay/internal/domain"
)

// Stats aggregates execution and queue counts for the dashboard.
func (s *Store) Stats(ctx context.Context) (domain.Stats, error) {
	stats := domain.Stats{
		ExecutionsByStatus: make(map[string]int64),
		PendingTasksByKind: make(map[string]int64),
	}

	if err := s.countInto(ctx,
		`select status, count(*) from executions group by status`,
		stats.ExecutionsByStatus,
	); err != nil {
		return stats, err
	}
	if err := s.countInto(ctx,
		`select kind, count(*) from tasks where status = 'pending' group by kind`,
		stats.PendingTasksByKind,
	); err != nil {
		return stats, err
	}
	if err := s.pool.QueryRow(ctx,
		`select count(*) from tasks where status = 'leased'`,
	).Scan(&stats.LeasedTasks); err != nil {
		return stats, fmt.Errorf("count leased tasks: %w", err)
	}
	return stats, nil
}

// countInto runs a "label, count" query into a map.
func (s *Store) countInto(ctx context.Context, query string, out map[string]int64) error {
	rows, err := s.pool.Query(ctx, query)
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
