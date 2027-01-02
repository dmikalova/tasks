package store

import (
	"context"
	"fmt"
	"strconv"

	"github.com/dmikalova/tasks/internal/task"
)

// newParent returns the task that can take child as a subtask. A new task has
// no child (nil). A subtask can have subtasks at any depth, so the parent
// cannot be the child or below it, and no task above the parent may block
// the child or its subtasks.
func (w work) newParent(ctx context.Context, id string, child *trow) (trow, error) {
	number, _ := task.ParseID(id)

	p, err := w.task(ctx, number)
	if err != nil || child == nil {
		return p, err
	}

	if p.Number == child.Number {
		return p, &task.Error{
			Kind:    task.Invalid,
			Message: p.ID + " cannot be its own subtask",
			Hint:    "Give another task as the parent",
		}
	}

	var below bool

	err = w.QueryRow(ctx, `
		WITH RECURSIVE up(number) AS (
			SELECT $1::bigint
			UNION
			SELECT t.parent FROM tasks.items t JOIN up ON t.number = up.number
			WHERE t.parent IS NOT NULL
		)
		SELECT EXISTS (SELECT FROM up WHERE number = $2::bigint)`,
		p.Number, child.Number).Scan(&below)
	if err != nil {
		return p, fmt.Errorf("look for a cycle: %w", err)
	}

	if below {
		return p, &task.Error{
			Kind:    task.Invalid,
			Message: p.ID + " is " + child.ID + " or below it, so it cannot be its parent",
			Hint:    "Give a task that is not below " + child.ID + ". See the subtasks with: tasks show " + child.ID,
		}
	}

	return p, w.notBlockedBy(ctx, child.Number, p.Number)
}

// notBlockedBy refuses a parent chain that blocks the child or one of its
// subtasks. A parent closes after its subtasks, so the two would wait for
// each other.
func (w work) notBlockedBy(ctx context.Context, child, parent int64) error {
	var item, blocker int64

	rows, err := w.Query(ctx, `
		WITH RECURSIVE up(number) AS (
			SELECT $1::bigint
			UNION
			SELECT t.parent FROM tasks.items t JOIN up ON t.number = up.number
			WHERE t.parent IS NOT NULL
		), below(number) AS (
			SELECT $2::bigint
			UNION
			SELECT t.number FROM tasks.items t JOIN below ON t.parent = below.number
		)
		SELECT b.item, b.blocker FROM tasks.item_blockers b
		WHERE b.item IN (SELECT number FROM below) AND b.blocker IN (SELECT number FROM up)
		ORDER BY b.item, b.blocker LIMIT 1`, parent, child)
	if err != nil {
		return fmt.Errorf("read the blockers: %w", err)
	}

	defer rows.Close()

	if !rows.Next() {
		return rows.Err()
	}

	if err := rows.Scan(&item, &blocker); err != nil {
		return fmt.Errorf("read the blockers: %w", err)
	}

	return parentBlocks(task.ID(item), task.ID(blocker))
}

func parentBlocks(child, parent string) error {
	return &task.Error{
		Kind:    task.Conflict,
		Message: parent + " cannot be above " + child + " and block it too",
		Hint:    "Remove the blocker: tasks unblock " + child + " --by " + parent,
	}
}

func openSubtasks(t task.Task) error {
	return &task.Error{
		Kind:    task.Conflict,
		Message: t.ID + " has " + strconv.Itoa(t.OpenSubtasks) + " open subtasks",
		Hint:    "Finish, drop or move them first. See them with: tasks show " + t.ID,
	}
}

func closedParent(id, status string) error {
	return &task.Error{
		Kind:    task.Conflict,
		Message: id + " is " + status + ", so it cannot have an open subtask",
		Hint:    "Open it first: tasks edit " + id + " --status ready",
	}
}

// moveDescendants puts every task below a task in its place.
func (w work) moveDescendants(ctx context.Context, number int64, p spot) error {
	_, err := w.Exec(ctx, `
		WITH RECURSIVE below(number) AS (
			SELECT number FROM tasks.items WHERE parent = $1::bigint
			UNION
			SELECT t.number FROM tasks.items t JOIN below ON t.parent = below.number
		)
		UPDATE tasks.items SET project_id = $2::bigint, docket_id = $3::bigint
		WHERE number IN (SELECT number FROM below)
		  AND (project_id, docket_id) IS DISTINCT FROM ($2::bigint, $3::bigint)`,
		number, p.projectID(), p.docketColumn())
	if err != nil {
		return fmt.Errorf("move the subtasks: %w", err)
	}

	return nil
}

func (w work) subtasks(ctx context.Context, number int64, out *[]task.Brief) error {
	return w.briefs(ctx, out, `
		SELECT x.number, x.project_id, x.title, x.status FROM tasks.items x
		WHERE x.parent = $1 AND `+w.seen("x", "$2", "$3")+`
		ORDER BY x.closed_at IS NOT NULL, x.ord, x.number`,
		number, w.tree.ids(), w.viewer.Account)
}

// hiddenOpenSubtask refuses to close a task that has an open subtask that
// the viewer cannot see. The count of the viewer is zero, so it needs the
// other check. The message does not name the subtask.
func (w work) hiddenOpenSubtask(ctx context.Context, t trow) error {
	if w.viewer.Role == task.Owner {
		return nil
	}

	var n int

	err := w.QueryRow(ctx, `
		SELECT count(*) FROM tasks.items
		WHERE parent = $1 AND closed_at IS NULL AND owner = $2`,
		t.Number, w.viewer.Account).Scan(&n)
	if err != nil {
		return fmt.Errorf("count the open subtasks: %w", err)
	}

	if n == 0 {
		return nil
	}

	return &task.Error{
		Kind:    task.Conflict,
		Message: t.ID + " has an open subtask that you cannot see",
		Hint:    "Ask the user to finish, drop or move it",
	}
}
