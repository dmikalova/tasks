package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/dmikalova/tasks/internal/task"
)

// The tables of an account and the query that reads their rows as JSON. An
// item part has no owner of its own: it follows the item.
var exportQueries = []struct{ name, query string }{
	{"projects", `SELECT to_jsonb(t) FROM tasks.projects t WHERE t.owner = $1 ORDER BY t.id`},
	{"items", `SELECT to_jsonb(t) FROM tasks.items t WHERE t.owner = $1 ORDER BY t.number`},
	{"milestones", `SELECT to_jsonb(t) FROM tasks.milestones t
		JOIN tasks.projects p ON p.id = t.project_id WHERE p.owner = $1 ORDER BY t.project_id, t.number`},
	{"notes", `SELECT to_jsonb(t) FROM tasks.item_notes t
		JOIN tasks.items i ON i.number = t.item WHERE i.owner = $1 ORDER BY t.id`},
	{"refs", `SELECT to_jsonb(t) FROM tasks.item_refs t
		JOIN tasks.items i ON i.number = t.item WHERE i.owner = $1 ORDER BY t.id`},
	{"costs", `SELECT to_jsonb(t) FROM tasks.item_costs t
		JOIN tasks.items i ON i.number = t.item WHERE i.owner = $1 ORDER BY t.item, t.thread`},
	{"blockers", `SELECT to_jsonb(t) FROM tasks.item_blockers t
		JOIN tasks.items i ON i.number = t.item WHERE i.owner = $1 ORDER BY t.item, t.blocker`},
}

var errNoAccount = errors.New("no account")

// Export returns every row of an account, for the data export of the login
// service.
func (s *Store) Export(ctx context.Context, account string) (map[string][]json.RawMessage, error) {
	if account == "" {
		return nil, errNoAccount
	}

	out := map[string][]json.RawMessage{}
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}

	err := pgx.BeginTxFunc(ctx, s.pool, opts, func(tx pgx.Tx) error {
		for _, q := range exportQueries {
			rows, err := tx.Query(ctx, q.query, account)
			if err != nil {
				return fmt.Errorf("export the %s: %w", q.name, err)
			}

			list, err := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
			if err != nil {
				return fmt.Errorf("export the %s: %w", q.name, err)
			}

			if list == nil {
				list = []json.RawMessage{}
			}

			out[q.name] = list
		}

		return nil
	})

	return out, err
}

// DeleteAccount deletes every row of an account. It is the same when no row
// is left, so the login service can try again.
func (s *Store) DeleteAccount(ctx context.Context, account string) error {
	if account == "" {
		return errNoAccount
	}

	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(
			ctx,
			`SELECT pg_advisory_xact_lock($1::bigint)`,
			writeLock,
		); err != nil {
			return fmt.Errorf("take the write lock: %w", err)
		}

		// The notes have no cascade, so they go first. One statement for all
		// the items, because an item can have a parent.
		for _, q := range []string{
			`DELETE FROM tasks.item_notes n USING tasks.items i
				WHERE i.number = n.item AND i.owner = $1`,
			`DELETE FROM tasks.items WHERE owner = $1`,
			`DELETE FROM tasks.projects WHERE owner = $1`,
		} {
			if _, err := tx.Exec(ctx, q, account); err != nil {
				return fmt.Errorf("delete the account data: %w", err)
			}
		}

		return nil
	})
}

// Claim gives the rows that nobody owns to an account. It exists for the step
// that gave the first rows an owner (T-138), and goes when that is done.
func (s *Store) Claim(ctx context.Context, account string) (projects, items int64, err error) {
	if account == "" {
		return 0, 0, errNoAccount
	}

	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(
			ctx,
			`SELECT pg_advisory_xact_lock($1::bigint)`,
			writeLock,
		); err != nil {
			return fmt.Errorf("take the write lock: %w", err)
		}

		rows, err := tx.Query(ctx, `SELECT slug FROM tasks.projects
			WHERE owner IS NULL AND parent_id IS NULL AND slug IN
				(SELECT slug FROM tasks.projects WHERE owner = $1 AND parent_id IS NULL)`, account)
		if err != nil {
			return fmt.Errorf("check the claim: %w", err)
		}

		clash, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return fmt.Errorf("check the claim: %w", err)
		}

		if len(clash) > 0 {
			return &task.Error{
				Kind: task.Conflict,
				Message: "the account has top projects with the same path as rows without an owner: " + strings.Join(
					clash,
					", ",
				),
				Hint: "Rename or archive those projects of the account, then claim again",
			}
		}

		tag, err := tx.Exec(
			ctx,
			`UPDATE tasks.projects SET owner = $1 WHERE owner IS NULL`,
			account,
		)
		if err != nil {
			return fmt.Errorf("claim the projects: %w", err)
		}

		projects = tag.RowsAffected()

		tag, err = tx.Exec(ctx, `UPDATE tasks.items SET owner = $1 WHERE owner IS NULL`, account)
		if err != nil {
			return fmt.Errorf("claim the items: %w", err)
		}

		items = tag.RowsAffected()

		return nil
	})

	return projects, items, err
}
