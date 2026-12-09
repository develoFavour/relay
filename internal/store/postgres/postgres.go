// Package postgres implements the store port on PostgreSQL.
package postgres

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Store is the PostgreSQL adapter for the persistence port.
type Store struct {
	pool *pgxpool.Pool
}

// New wraps a connection pool. The caller owns the pool's lifecycle.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Ping checks database reachability.
func (s *Store) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}
