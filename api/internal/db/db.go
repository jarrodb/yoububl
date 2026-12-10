// Package db owns the pgx connection pool.
package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
)

// Pool wraps a pgx pool.
type Pool struct {
	*pgxpool.Pool
}

// New opens a pool for databaseURL and pings it once.
func New(ctx context.Context, databaseURL string) (*Pool, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open pool: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping: %w", err)
	}

	return &Pool{Pool: pool}, nil
}

// Stdlib returns a database/sql handle over the pool, for goose. Closing it
// does not close the pool.
func (p *Pool) Stdlib() *sql.DB {
	return stdlib.OpenDBFromPool(p.Pool)
}
