package store

import (
	"context"
	"fmt"
	"strconv"

	"github.com/dmikalova/tasks/internal/task"
)

// parentItem returns the item that can take child as a subtask. A new item has
// the zero child.
func (w work) parentItem(ctx context.Context, id string, child task.Item) (task.Item, error) {
	number, _ := task.ParseID(id)

	p, err := w.item(ctx, number)
	if err != nil {
		return p, err
	}

	switch {
	case p.Number == child.Number:
		return p, &task.Error{
			Kind:    task.Invalid,
			Message: p.ID + " cannot be its own subtask",
			Hint:    "Give another item as the parent",
		}
	case p.Parent != "":
		return p, &task.Error{
			Kind:    task.Invalid,
			Message: p.ID + " is a subtask of " + p.Parent + ", and a subtask has no subtasks",
			Hint:    "Use " + p.Parent + " as the parent",
		}
	case child.OpenSubtasks+child.ClosedSubtasks > 0:
		return p, &task.Error{
			Kind:    task.Invalid,
			Message: child.ID + " has subtasks, so it cannot be a subtask",
			Hint:    "Move its subtasks first. See them with: tasks show " + child.ID,
		}
	}

	return p, w.notBlockedBy(ctx, child, p)
}

// notBlockedBy refuses a parent that blocks the child. The parent closes after
// the child, so the two would wait for each other.
func (w work) notBlockedBy(ctx context.Context, child, parent task.Item) error {
	var blocked bool

	err := w.QueryRow(ctx, `
		SELECT EXISTS (SELECT FROM tasks.item_blockers WHERE item = $1 AND blocker = $2)`,
		child.Number, parent.Number).Scan(&blocked)
	if err != nil {
		return fmt.Errorf("read the blockers: %w", err)
	}

	if blocked {
		return parentBlocks(child.ID, parent.ID)
	}

	return nil
}

func parentBlocks(child, parent string) error {
	return &task.Error{
		Kind:    task.Conflict,
		Message: parent + " cannot be the parent of " + child + " and block it too",
		Hint:    "Remove the blocker: tasks unblock " + child + " --by " + parent,
	}
}

// inherit gives a new subtask the place of its parent.
func (w work) inherit(ctx context.Context, req *task.NewItem) (*int64, error) {
	if req.Parent == "" {
		return nil, nil
	}

	p, err := w.parentItem(ctx, req.Parent, task.Item{})
	if err != nil {
		return nil, err
	}

	if task.Closed(p.Status) && !task.Closed(req.Status) {
		return nil, closedParent(p.ID, p.Status)
	}

	req.Project, req.Milestone = p.Project, p.Milestone

	return &p.Number, nil
}

// place returns the parent of the item after the patch. It adds the project
// and the milestone of a new parent to the patch.
func (w work) place(ctx context.Context, old task.Item, p *task.ItemPatch) (*int64, error) {
	status := old.Status
	if p.Status.Set {
		status = p.Status.Value
	}

	if task.Closed(status) && old.OpenSubtasks > 0 {
		return nil, openSubtasks(old)
	}

	id := old.Parent
	if p.Parent.Set {
		id = p.Parent.Value
	}

	if id == "" {
		return nil, nil
	}

	parent, err := w.parentItem(ctx, id, old)
	if err != nil {
		return nil, err
	}

	if task.Closed(parent.Status) && !task.Closed(status) {
		return nil, closedParent(parent.ID, parent.Status)
	}

	if !p.Parent.Set && movesAway(old, *p) {
		return nil, &task.Error{
			Kind:    task.Invalid,
			Message: old.ID + " is a subtask, so it stays in the project and the milestone of " + old.Parent,
			Hint:    "Move " + old.Parent + ", or take it out first: tasks edit " + old.ID + " --parent none",
		}
	}

	p.Project = task.Some(parent.Project)
	p.Milestone = task.Null[int]()

	if parent.Milestone != nil {
		p.Milestone = task.Some(*parent.Milestone)
	}

	return &parent.Number, nil
}

func movesAway(old task.Item, p task.ItemPatch) bool {
	if p.Project.Set && p.Project.Value != old.Project {
		return true
	}

	if !p.Milestone.Set {
		return false
	}

	if p.Milestone.Null || old.Milestone == nil {
		return !p.Milestone.Null || old.Milestone != nil
	}

	return p.Milestone.Value != *old.Milestone
}

func openSubtasks(it task.Item) error {
	return &task.Error{
		Kind:    task.Conflict,
		Message: it.ID + " has " + strconv.Itoa(it.OpenSubtasks) + " open subtasks",
		Hint:    "Finish, drop or move them first. See them with: tasks show " + it.ID,
	}
}

func closedParent(id, status string) error {
	return &task.Error{
		Kind:    task.Conflict,
		Message: id + " is " + status + ", so it cannot have an open subtask",
		Hint:    "Open it first: tasks status " + id + " ready",
	}
}

// moveSubtasks puts the subtasks in the project and the milestone of the item.
func (w work) moveSubtasks(ctx context.Context, number int64) error {
	_, err := w.Exec(ctx, `
		UPDATE tasks.items s SET project_id = p.project_id, milestone = p.milestone
		FROM tasks.items p
		WHERE p.number = $1 AND s.parent = p.number
		  AND (s.project_id, s.milestone) IS DISTINCT FROM (p.project_id, p.milestone)`, number)
	if err != nil {
		return fmt.Errorf("move the subtasks: %w", err)
	}

	return nil
}

func (w work) subtasks(ctx context.Context, number int64, out *[]task.Brief) error {
	return w.briefs(ctx, out, `
		SELECT x.number, x.project_id, x.title, x.status FROM tasks.items x
		WHERE x.parent = $1 AND x.project_id = ANY($2::bigint[])
		ORDER BY x.closed_at IS NOT NULL, x.priority, x.number`, number, w.tree.ids())
}
