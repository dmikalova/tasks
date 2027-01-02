package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/dmikalova/tasks/internal/task"
)

// pair is a task with one of its blockers.
type pair struct{ blocked, blocker int64 }

// hiddenBlockers returns the open blockers that agents do not see, of the tasks
// that agents see. An agent does not know about them, so it would start the
// task.
func (w work) hiddenBlockers(ctx context.Context) (map[pair]bool, error) {
	_, visible := w.tree.byVisibility()

	rows, err := w.Query(ctx, `
		SELECT b.item, b.blocker
		FROM tasks.item_blockers b
		JOIN tasks.items i ON i.number = b.item AND `+agentSees("i")+`
		JOIN tasks.items x ON x.number = b.blocker AND NOT `+agentSees("x")+`
		WHERE x.closed_at IS NULL AND i.owner = $2 AND x.owner = $2
		ORDER BY b.item, b.blocker`, visible, w.viewer.Account)
	if err != nil {
		return nil, fmt.Errorf("read the private blockers: %w", err)
	}

	out := map[pair]bool{}

	var p pair

	_, err = pgx.ForEachRow(rows, []any{&p.blocked, &p.blocker}, func() error {
		out[p] = true

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the private blockers: %w", err)
	}

	return out, nil
}

// keepBlockers runs a change of the owner, and refuses it if it hides an open
// blocker from the agents. It holds for the owner and for an agent: an agent
// can make a task of the user unseen by moving its parent.
func (w work) keepBlockers(ctx context.Context, change func() error) error {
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
			return w.hiddenError(p)
		}
	}

	return nil
}

func (w work) hiddenError(p pair) error {
	if w.viewer.Role != task.Owner {
		return &task.Error{
			Kind:    task.Conflict,
			Message: "this change would hide a blocker of " + task.ID(p.blocked) + " from agents",
			Hint:    "Ask the user to make the change",
		}
	}

	blocked, blocker := task.ID(p.blocked), task.ID(p.blocker)

	return &task.Error{
		Kind:    task.Conflict,
		Message: blocker + " blocks " + blocked + ", and agents would see only " + blocked,
		Hint:    "Unblock it first: tasks unblock " + blocked + " --by " + blocker,
	}
}

// agentSees is the condition that an agent sees a task, in SQL over the
// visible projects $1: in one of them, or without a project and written by
// an agent.
func agentSees(alias string) string {
	return "(COALESCE(" + alias + ".project_id = ANY($1::bigint[]), false) OR (" + alias +
		".project_id IS NULL AND " + alias + ".source = 'agent'))"
}
