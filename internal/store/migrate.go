package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/dmikalova/tasks/internal/task"
)

// Migrate moves the rows of the first model (milestones and priorities) to
// the docket model. The server runs it at the start. It runs under the write
// lock, in one transaction, and the second run changes nothing: each step
// acts only on the rows that it has not reached.
//
// The old columns (items.milestone, items.priority, projects.priority) and
// the table milestones stay, unread, until a later step drops them.
func (s *Store) Migrate(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(
			ctx,
			`SELECT pg_advisory_xact_lock($1::bigint)`,
			writeLock,
		); err != nil {
			return fmt.Errorf("take the write lock: %w", err)
		}

		for _, step := range migrationSteps {
			if _, err := tx.Exec(ctx, step.sql, step.args...); err != nil {
				return fmt.Errorf("migrate: %s: %w", step.name, err)
			}
		}

		return nil
	})
}

// The steps run in this order.
var migrationSteps = []struct {
	name, sql string
	args      []any
}{
	// Each owner gets Code, Life and Work. Code has a tier for each milestone
	// that the tasks used, at least three, and at most the limit.
	{"dockets", `
		INSERT INTO tasks.dockets (owner, name, tiers)
		SELECT o.owner, d.name,
		       CASE WHEN d.position = 1
		            THEN LEAST($1::int, GREATEST(3, COALESCE(m.most, 0))) ELSE 3 END
		FROM (SELECT owner FROM tasks.projects UNION SELECT owner FROM tasks.items) o
		CROSS JOIN unnest($2::text[]) WITH ORDINALITY AS d(name, position)
		LEFT JOIN (SELECT owner, max(milestone) AS most FROM tasks.items GROUP BY owner) m
		       ON m.owner = o.owner
		ORDER BY o.owner, d.position
		ON CONFLICT (owner, name) DO NOTHING`, []any{task.MaxTiers, defaultDockets}},
	// Every project of the first model is in Code.
	{"project dockets", `
		UPDATE tasks.projects p SET docket_id = COALESCE(
			(SELECT d.id FROM tasks.dockets d WHERE d.owner = p.owner AND d.name = $1::text),
			(SELECT min(d.id) FROM tasks.dockets d WHERE d.owner = p.owner))
		WHERE p.docket_id IS NULL`, []any{defaultDockets[0]}},
	// Milestone 1 is tier A, 2 is B and so on. A subtask keeps no tier: it
	// follows its top task. A task without a milestone goes into the Reserve.
	// Only a task that has no order yet: a tier that the user set later stays.
	{"tiers", `
		UPDATE tasks.items SET tier = LEAST(milestone, $1::int)
		WHERE ord = 0 AND tier IS NULL AND milestone IS NOT NULL AND parent IS NULL`,
		[]any{task.MaxTiers}},
	// The old order (project priority, task priority, number) gives the first
	// order. It starts after the orders that exist, so a run after new rows
	// does not mix the two.
	{"order", `
		UPDATE tasks.items i SET ord = r.position + r.base
		FROM (
			SELECT x.number,
			       row_number() OVER (PARTITION BY x.owner
			                          ORDER BY COALESCE(p.priority, 3), x.priority, x.number) AS position,
			       (SELECT COALESCE(max(o.ord), 0) FROM (
			           SELECT ord FROM tasks.items WHERE owner = x.owner
			           UNION ALL SELECT ord FROM tasks.initiatives WHERE owner = x.owner) o) AS base
			FROM tasks.items x LEFT JOIN tasks.projects p ON p.id = x.project_id
			WHERE x.ord = 0
		) r
		WHERE i.number = r.number`, nil},
}
