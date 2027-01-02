package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/dmikalova/tasks/internal/task"
)

// pair is an item with one of its blockers.
type pair struct{ item, blocker int64 }

// hiddenBlockers returns the open private blockers of the items that agents
// see. An agent does not know about them, so it would start the item.
func (w work) hiddenBlockers(ctx context.Context) (map[pair]bool, error) {
	private, visible := w.tree.byVisibility()

	rows, err := w.Query(ctx, `
		SELECT b.item, b.blocker
		FROM tasks.item_blockers b
		JOIN tasks.items i ON i.number = b.item AND i.project_id = ANY($1::bigint[])
		JOIN tasks.items x ON x.number = b.blocker AND x.project_id = ANY($2::bigint[])
		WHERE x.closed_at IS NULL
		ORDER BY b.item, b.blocker`, visible, private)
	if err != nil {
		return nil, fmt.Errorf("read the private blockers: %w", err)
	}

	out := map[pair]bool{}

	var p pair

	_, err = pgx.ForEachRow(rows, []any{&p.item, &p.blocker}, func() error {
		out[p] = true

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the private blockers: %w", err)
	}

	return out, nil
}

// keepBlockers runs a change of the owner, and refuses it if it hides an open
// blocker from the agents. An agent cannot make such a change.
func (w work) keepBlockers(ctx context.Context, change func() error) error {
	if w.viewer.Role != task.Owner {
		return change()
	}

	before, err := w.hiddenBlockers(ctx)
	if err != nil {
		return err
	}

	if err := change(); err != nil {
		return err
	}

	if w.tree, err = loadTree(ctx, w.Tx, w.viewer); err != nil {
		return err
	}

	after, err := w.hiddenBlockers(ctx)
	if err != nil {
		return err
	}

	for p := range after {
		if !before[p] {
			return hiddenError(p)
		}
	}

	return nil
}

func hiddenError(p pair) error {
	item, blocker := task.ID(p.item), task.ID(p.blocker)

	return &task.Error{
		Kind:    task.Conflict,
		Message: blocker + " blocks " + item + ", and agents would see only " + item,
		Hint:    "Unblock it first: tasks unblock " + item + " --by " + blocker,
	}
}
