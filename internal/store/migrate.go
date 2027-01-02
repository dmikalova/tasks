package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Migrate gives each project without a docket the docket Code. The server
// runs it at the start, under the write lock, and a second run changes
// nothing. A project that the revision before the docket model adds during a
// deploy has no docket until the next start.
func (s *Store) Migrate(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(
			ctx,
			`SELECT pg_advisory_xact_lock($1::bigint)`,
			writeLock,
		); err != nil {
			return fmt.Errorf("take the write lock: %w", err)
		}

		_, err := tx.Exec(ctx, `
			UPDATE tasks.projects p SET docket_id = COALESCE(
				(SELECT d.id FROM tasks.dockets d WHERE d.owner = p.owner AND d.name = $1::text),
				(SELECT min(d.id) FROM tasks.dockets d WHERE d.owner = p.owner))
			WHERE p.docket_id IS NULL`, defaultDockets[0])
		if err != nil {
			return fmt.Errorf("migrate: project dockets: %w", err)
		}

		return nil
	})
}
