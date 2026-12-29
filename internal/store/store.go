// Package store keeps the projects and the items in Postgres.
//
// Every method takes the viewer. The store reads the project tree first, and
// drops the projects that the viewer must not see. Each query then names the
// visible projects, so a private item cannot reach an agent (ADR 0002).
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dmikalova/tasks/internal/task"
)

// Store is a connection pool with the queries of the tracker.
type Store struct {
	pool *pgxpool.Pool
}

// Open makes the pool. It connects at the first query, so the server starts
// and reports its health without the database.
func Open(ctx context.Context, databaseURL string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		// The pgx error can hold a part of the URL, which has the password.
		return nil, errors.New("the database URL is not valid")
	}

	// The transaction pooler of Supabase gives each transaction another
	// backend, so a prepared statement of one is absent on the next.
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	cfg.ConnConfig.StatementCacheCapacity = 0
	cfg.ConnConfig.DescriptionCacheCapacity = 0

	cfg.MaxConns = 4
	cfg.MaxConnIdleTime = time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("make the database pool: %w", err)
	}

	return &Store{pool: pool}, nil
}

// Close releases the pool.
func (s *Store) Close() { s.pool.Close() }

// work is one transaction of one viewer with the projects that they see.
type work struct {
	pgx.Tx
	viewer task.Viewer
	tree   *tree
}

// read runs f on one snapshot of the database.
func (s *Store) read(ctx context.Context, v task.Viewer, f func(work) error) error {
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}

	return pgx.BeginTxFunc(ctx, s.pool, opts, func(tx pgx.Tx) error {
		return withTree(ctx, tx, v, f)
	})
}

// writeLock is the advisory lock that every write takes.
const writeLock = 7_265_001

// write runs f with every other write locked out. So a check for a cycle, a
// claim or a visibility stays true until the commit.
func (s *Store) write(ctx context.Context, v task.Viewer, f func(work) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(
			ctx,
			`SELECT pg_advisory_xact_lock($1::bigint)`,
			writeLock,
		); err != nil {
			return fmt.Errorf("take the write lock: %w", err)
		}

		return withTree(ctx, tx, v, f)
	})
}

func withTree(ctx context.Context, tx pgx.Tx, v task.Viewer, f func(work) error) error {
	t, err := loadTree(ctx, tx, v)
	if err != nil {
		return err
	}

	return f(work{Tx: tx, viewer: v, tree: t})
}
