package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/dmikalova/tasks/internal/task"
)

// The number of items in a list.
const (
	defaultLimit = 200
	maxLimit     = 1000
)

// itemOrder is the order of ADR 0001, with each subtask after its parent. A
// sort puts the backlog last, because NULL sorts after every number.
const itemOrder = ` ORDER BY p.priority, i.milestone, COALESCE(up.priority, i.priority),
	COALESCE(i.parent, i.number), i.parent IS NOT NULL, i.priority, i.number`

// query is a SELECT of items with its arguments.
type query struct {
	where []string
	args  []any
}

// add adds a condition. Each %s of cond is the value.
func (q *query) add(cond string, value any) {
	q.args = append(q.args, value)
	q.where = append(q.where, strings.ReplaceAll(cond, "%s", "$"+strconv.Itoa(len(q.args))))
}

// items reads the items that q picks. It names the body only with body.
func (w work) items(ctx context.Context, q query, body bool, tail string) ([]task.Item, error) {
	column := `''`
	if body {
		column = `i.body`
	}

	args := append(slices.Clone(q.args), w.tree.ids())
	visible := "$" + strconv.Itoa(len(args))

	rows, err := w.Query(ctx, `
		SELECT i.number, i.project_id, i.title, `+column+`, i.milestone, i.status, i.priority,
		       i.source, i.created_at, i.updated_at, i.started_at, i.closed_at,
		       ARRAY(
		           SELECT b.blocker FROM tasks.item_blockers b
		           JOIN tasks.items x ON x.number = b.blocker
		           WHERE b.item = i.number AND x.closed_at IS NULL
		             AND x.project_id = ANY(`+visible+`::bigint[])
		           ORDER BY b.blocker
		       ),
		       i.parent, sub.open, sub.closed
		FROM tasks.items i
		JOIN tasks.projects p ON p.id = i.project_id
		LEFT JOIN tasks.items up ON up.number = i.parent
		CROSS JOIN LATERAL (
		    SELECT count(*) FILTER (WHERE s.closed_at IS NULL) AS open,
		           count(s.closed_at) AS closed
		    FROM tasks.items s WHERE s.parent = i.number
		) sub
		WHERE `+strings.Join(q.where, " AND ")+itemOrder+tail, args...)
	if err != nil {
		return nil, fmt.Errorf("read the items: %w", err)
	}

	out, err := pgx.CollectRows(rows, w.scanItem)
	if err != nil {
		return nil, fmt.Errorf("read the items: %w", err)
	}

	return out, nil
}

func (w work) scanItem(row pgx.CollectableRow) (task.Item, error) {
	var (
		it       task.Item
		project  int64
		blockers []int64
		parent   *int64
	)

	err := row.Scan(&it.Number, &project, &it.Title, &it.Body, &it.Milestone, &it.Status,
		&it.Priority, &it.Source, &it.CreatedAt, &it.UpdatedAt, &it.StartedAt, &it.ClosedAt,
		&blockers, &parent, &it.OpenSubtasks, &it.ClosedSubtasks)
	if err != nil {
		return it, err
	}

	it.ID = task.ID(it.Number)
	it.Project = w.tree.byID[project].path

	if parent != nil {
		it.Parent = task.ID(*parent)
	}

	it.OpenBlockers = make([]string, 0, len(blockers))

	for _, b := range blockers {
		it.OpenBlockers = append(it.OpenBlockers, task.ID(b))
	}

	return it, nil
}

// item returns one item, or the same error for an item that does not exist
// and one that the viewer must not see.
func (w work) item(ctx context.Context, number int64) (task.Item, error) {
	var q query

	q.add("i.number = %s", number)
	q.add("i.project_id = ANY(%s::bigint[])", w.tree.ids())

	found, err := w.items(ctx, q, true, "")
	if err != nil {
		return task.Item{}, err
	}

	if len(found) == 0 {
		return task.Item{}, task.NoItem(number)
	}

	return found[0], nil
}

// Items lists the items that match the filter.
func (s *Store) Items(
	ctx context.Context,
	v task.Viewer,
	f task.Filter,
) (task.ItemList, error) {
	out := task.ItemList{Items: []task.Item{}}

	if err := f.Validate(); err != nil {
		return out, err
	}

	if f.Limit <= 0 {
		f.Limit = defaultLimit
	}

	err := s.read(ctx, v, func(w work) error {
		scope, err := w.tree.scope(f.Project)
		if err != nil {
			return err
		}

		q := filterQuery(f, scope)

		err = w.QueryRow(ctx,
			`SELECT count(*) FROM tasks.items i WHERE `+strings.Join(q.where, " AND "), q.args...).
			Scan(&out.Total)
		if err != nil {
			return fmt.Errorf("count the items: %w", err)
		}

		tail := " LIMIT " + strconv.Itoa(min(f.Limit, maxLimit)) +
			" OFFSET " + strconv.Itoa(max(f.Offset, 0))

		out.Items, err = w.items(ctx, q, false, tail)

		return err
	})

	return out, err
}

func filterQuery(f task.Filter, scope []int64) query {
	var q query

	q.add("i.project_id = ANY(%s::bigint[])", scope)

	if f.Milestone != nil {
		q.add("i.milestone = %s", *f.Milestone)
	}

	if f.Backlog {
		q.where = append(q.where, "i.milestone IS NULL")
	}

	if len(f.Statuses) > 0 {
		q.add("i.status = ANY(%s::text[])", f.Statuses)
	}

	if f.Open {
		q.where = append(q.where, "i.closed_at IS NULL")
	}

	if f.Text != "" {
		escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(f.Text)
		q.add("(i.title ILIKE %s OR i.body ILIKE %s OR 'T-' || i.number ILIKE %s)", "%"+escaped+"%")
	}

	return q
}

// Next returns what waits for the user, what is in work, and the next items
// that nothing blocks, in the order of ADR 0001.
func (s *Store) Next(
	ctx context.Context,
	v task.Viewer,
	project string,
	limit int,
) (task.Next, error) {
	out := task.Next{Waiting: []task.Item{}, Active: []task.Item{}, Next: []task.Item{}}

	err := s.read(ctx, v, func(w work) error {
		scope, err := w.tree.scope(project)
		if err != nil {
			return err
		}

		open, err := w.items(ctx, filterQuery(task.Filter{Open: true}, scope), false, "")
		if err != nil {
			return err
		}

		for _, it := range open {
			switch {
			case it.Status == task.StatusWaiting:
				out.Waiting = append(out.Waiting, it)
			case it.Status == task.StatusActive || it.Status == task.StatusInReview:
				out.Active = append(out.Active, it)
			// The parent stands for its subtasks.
			case it.Parent == "" && len(it.OpenBlockers) == 0 && len(out.Next) < limit:
				out.Next = append(out.Next, it)
			}
		}

		return nil
	})

	return out, err
}

// Item returns an item with its notes, refs, blockers and costs.
func (s *Store) Item(ctx context.Context, v task.Viewer, number int64) (task.Detail, error) {
	var out task.Detail

	err := s.read(ctx, v, func(w work) error {
		it, err := w.item(ctx, number)
		if err != nil {
			return err
		}

		out.Item = it

		return errors.Join(
			w.notes(ctx, number, &out.Notes),
			w.refs(ctx, number, &out.Refs),
			w.costs(ctx, number, &out.Costs),
			w.subtasks(ctx, number, &out.Subtasks),
			w.links(ctx, "blocker", "item", number, &out.BlockedBy),
			w.links(ctx, "item", "blocker", number, &out.Blocks),
		)
	})

	return out, err
}

// links reads the visible items in the column want whose other end is number.
func (w work) links(ctx context.Context, want, have string, number int64, out *[]task.Brief) error {
	return w.briefs(ctx, out, `
		SELECT x.number, x.project_id, x.title, x.status
		FROM tasks.item_blockers b JOIN tasks.items x ON x.number = b.`+want+`
		WHERE b.`+have+` = $1 AND x.project_id = ANY($2::bigint[])
		ORDER BY x.number`, number, w.tree.ids())
}

// briefs reads the number, the project, the title and the status of items.
func (w work) briefs(ctx context.Context, out *[]task.Brief, sql string, args ...any) error {
	rows, err := w.Query(ctx, sql, args...)
	if err != nil {
		return fmt.Errorf("read the linked items: %w", err)
	}

	*out, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (task.Brief, error) {
		var (
			b           task.Brief
			id, project int64
		)

		if err := row.Scan(&id, &project, &b.Title, &b.Status); err != nil {
			return b, err
		}

		b.ID, b.Project = task.ID(id), w.tree.byID[project].path

		return b, nil
	})
	if err != nil {
		return fmt.Errorf("read the linked items: %w", err)
	}

	return nil
}

// AddItem adds an item.
func (s *Store) AddItem(ctx context.Context, v task.Viewer, req task.NewItem) (task.Item, error) {
	var out task.Item

	if err := req.Validate(); err != nil {
		return out, err
	}

	if req.Status == "" {
		req.Status = task.StatusIdea
	}

	if req.Priority == 0 {
		req.Priority = task.DefaultPriority
	}

	if req.Source == "" {
		req.Source = string(v.Role)
	}

	err := s.write(ctx, v, func(w work) error {
		parent, err := w.inherit(ctx, &req)
		if err != nil {
			return err
		}

		n, err := w.target(req.Project)
		if err != nil {
			return err
		}

		var number int64

		err = w.QueryRow(
			ctx,
			`
			INSERT INTO tasks.items
				(project_id, title, body, milestone, status, priority, source, started_at, closed_at,
				 parent, owner)
			VALUES ($1, $2, $3, $4::integer, $5, $6, $7,
				CASE WHEN $8::boolean THEN now() END,
				CASE WHEN $9::boolean THEN now() END, $10::bigint, $11)
			RETURNING number`,
			n.id,
			req.Title,
			req.Body,
			req.Milestone,
			req.Status,
			req.Priority,
			req.Source,
			req.Status == task.StatusActive,
			task.Closed(req.Status),
			parent,
			v.Account,
		).Scan(&number)
		if err != nil {
			return fmt.Errorf("add the item: %w", err)
		}

		out, err = w.item(ctx, number)

		return err
	})

	return out, err
}

// target returns the project that an item goes into.
func (w work) target(path string) (*node, error) {
	n, err := w.tree.find(path)
	if err != nil {
		return nil, err
	}

	if a := w.tree.archivedAt(path); a != nil {
		return nil, archivedError(a, "the project "+path+" is archived")
	}

	return n, nil
}

// archivedError tells to restore a, the highest archived project of a path.
func archivedError(a *node, message string) error {
	return &task.Error{
		Kind:    task.Conflict,
		Message: message,
		Hint:    "Restore " + a.path + ": tasks project edit " + a.path + " --archived=false",
	}
}

// EditItem changes an item. With IfStatus it changes only an item that has
// this status now.
func (s *Store) EditItem(
	ctx context.Context,
	v task.Viewer,
	number int64,
	p task.ItemPatch,
) (task.Item, error) {
	var out task.Item

	if err := p.Validate(); err != nil {
		return out, err
	}

	err := s.write(ctx, v, func(w work) error {
		old, err := w.item(ctx, number)
		if err != nil {
			return err
		}

		if p.IfStatus.Set && p.IfStatus.Value != old.Status {
			return &task.Error{
				Kind:    task.Conflict,
				Message: old.ID + " is " + old.Status + ", not " + p.IfStatus.Value,
				Hint:    "Another thread can have it. Read it with: tasks show " + old.ID,
				Status:  old.Status,
			}
		}

		if v.Role != task.Owner {
			if err := agentMayEdit(old, p); err != nil {
				return err
			}
		}

		parent, err := w.place(ctx, old, &p)
		if err != nil {
			return err
		}

		project, err := w.move(old, p)
		if err != nil {
			return err
		}

		err = w.keepBlockers(ctx, func() error {
			if err := w.updateItem(ctx, old, project, parent, p); err != nil {
				return err
			}

			return w.moveSubtasks(ctx, number)
		})
		if err != nil {
			return err
		}

		out, err = w.item(ctx, number)

		return err
	})

	return out, err
}

// agentMayEdit keeps the words of the user as they are.
func agentMayEdit(old task.Item, p task.ItemPatch) error {
	if p.Source.Set && p.Source.Value != old.Source {
		return &task.Error{
			Kind:    task.Forbidden,
			Message: "an agent cannot change the source of an item",
			Hint:    "Leave source out",
		}
	}

	title := p.Title.Set && p.Title.Value != old.Title
	body := p.Body.Set && p.Body.Value != old.Body

	if old.Source == task.SourceUser && (title || body) {
		return &task.Error{
			Kind:    task.Forbidden,
			Message: "the user wrote " + old.ID + ", so an agent cannot change its title or body",
			Hint:    `Add a note instead: tasks note ` + old.ID + ` "TEXT"`,
		}
	}

	return nil
}

// move returns the ID of the project that the item is in after the patch, or
// nil for the same one.
func (w work) move(old task.Item, p task.ItemPatch) (*int64, error) {
	if !p.Project.Set || p.Project.Value == old.Project {
		return nil, nil
	}

	n, err := w.target(p.Project.Value)
	if err != nil {
		return nil, err
	}

	return &n.id, nil
}

func (w work) updateItem(
	ctx context.Context,
	old task.Item,
	project, parent *int64,
	p task.ItemPatch,
) error {
	status := old.Status
	if p.Status.Set {
		status = p.Status.Value
	}

	var milestone any = old.Milestone
	if p.Milestone.Set {
		milestone = arg(p.Milestone)
	}

	_, err := w.Exec(ctx, `
		UPDATE tasks.items SET
			project_id = COALESCE($2::bigint, project_id),
			title      = COALESCE($3::text, title),
			body       = COALESCE($4::text, body),
			milestone  = $5::integer,
			status     = $6,
			priority   = COALESCE($7::smallint, priority),
			source     = COALESCE($8::text, source),
			started_at = CASE WHEN $9::boolean THEN COALESCE(started_at, now()) ELSE started_at END,
			closed_at  = CASE WHEN $10::boolean THEN COALESCE(closed_at, now()) END,
			parent     = $11::bigint,
			updated_at = now()
		WHERE number = $1::bigint`,
		old.Number, project, arg(p.Title), arg(p.Body), milestone, status, arg(p.Priority),
		arg(p.Source), status == task.StatusActive, task.Closed(status), parent)
	if err != nil {
		return fmt.Errorf("change the item: %w", err)
	}

	return nil
}
