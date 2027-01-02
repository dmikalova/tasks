package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/dmikalova/tasks/internal/task"
)

// Projects lists the projects by path. It leaves out the archived ones
// unless archived is true.
func (s *Store) Projects(
	ctx context.Context,
	v task.Viewer,
	archived bool,
) ([]task.Project, error) {
	out := []task.Project{}

	err := s.read(ctx, v, func(w work) error {
		counts, err := w.counts(ctx)
		if err != nil {
			return err
		}

		for _, n := range w.tree.all() {
			if n.archived && !archived {
				continue
			}

			p := w.tree.project(n)
			p.Open, p.Done = counts[n.id].open, counts[n.id].done
			out = append(out, p)
		}

		return nil
	})

	return out, err
}

type count struct{ open, done int }

// counts returns the open and the done items of each visible project.
func (w work) counts(ctx context.Context) (map[int64]count, error) {
	rows, err := w.Query(ctx, `
		SELECT project_id,
		       count(*) FILTER (WHERE closed_at IS NULL),
		       count(*) FILTER (WHERE status = 'done')
		FROM tasks.items WHERE project_id = ANY($1::bigint[]) GROUP BY project_id`, w.tree.ids())
	if err != nil {
		return nil, fmt.Errorf("count the items: %w", err)
	}

	out := map[int64]count{}

	var (
		id int64
		c  count
	)

	_, err = pgx.ForEachRow(rows, []any{&id, &c.open, &c.done}, func() error {
		out[id] = c

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("count the items: %w", err)
	}

	return out, nil
}

// project returns one project with its counts.
func (w work) project(ctx context.Context, path string) (task.Project, error) {
	t, err := loadTree(ctx, w.Tx, w.viewer)
	if err != nil {
		return task.Project{}, err
	}

	w.tree = t

	n, err := t.find(path)
	if err != nil {
		return task.Project{}, err
	}

	counts, err := w.counts(ctx)
	if err != nil {
		return task.Project{}, err
	}

	p := w.tree.project(n)
	p.Open, p.Done = counts[n.id].open, counts[n.id].done

	return p, nil
}

// AddProject adds a project. A project that the owner adds at the top level
// is private by default, and one below another takes the visibility of that.
func (s *Store) AddProject(
	ctx context.Context,
	v task.Viewer,
	req task.NewProject,
) (task.Project, error) {
	var out task.Project

	if err := req.Validate(); err != nil {
		return out, err
	}

	if v.Role != task.Owner && req.Visibility == task.Private {
		return out, visibilityError()
	}

	err := s.write(ctx, v, func(w work) error {
		parentPath, slug := split(req.Path)

		parent, err := w.parent(parentPath)
		if err != nil {
			return err
		}

		if req.Name == "" {
			req.Name = slug
		}

		if req.Visibility == "" {
			req.Visibility = defaultVisibility(v, parent)
		}

		if err := checkVisibility(req.Visibility, parent); err != nil {
			return err
		}

		d, err := w.newDocket(parent, req.Docket)
		if err != nil {
			return err
		}

		if req.Order == "" {
			req.Order = task.OrderRanked
		}

		_, err = w.Exec(
			ctx,
			`
			INSERT INTO tasks.projects
				(parent_id, slug, name, description, docket_id, task_order, visibility, owner)
			VALUES ($1::bigint, $2, $3, $4, $5, $6, $7, $8)`,
			parent.ref(),
			slug,
			req.Name,
			req.Description,
			d.id,
			req.Order,
			req.Visibility,
			v.Account,
		)
		if err != nil {
			return pathError(err, req.Path)
		}

		out, err = w.project(ctx, req.Path)

		return err
	})

	return out, err
}

// parent returns the project at path. The empty path is the top level.
func (w work) parent(path string) (*node, error) {
	if path == "" {
		return &node{}, nil
	}

	return w.tree.find(path)
}

// ref returns the ID for a parent_id column.
func (n *node) ref() *int64 {
	if n.id == 0 {
		return nil
	}

	return &n.id
}

func defaultVisibility(v task.Viewer, parent *node) string {
	if parent.private || (parent.id == 0 && v.Role == task.Owner) {
		return task.Private
	}

	return task.Agents
}

// checkVisibility refuses a value that has no effect: a project below a
// private one is always private.
func checkVisibility(visibility string, parent *node) error {
	if visibility == task.Agents && parent.private {
		return &task.Error{
			Kind:    task.Invalid,
			Message: "a project below the private project " + parent.path + " is always private",
			Hint:    "Make " + parent.path + " visible, or put the project somewhere else",
		}
	}

	return nil
}

func visibilityError() error {
	return &task.Error{
		Kind:    task.Forbidden,
		Message: "an agent cannot change who sees a project",
		Hint:    "Ask the user to do it",
	}
}

// pathError turns a taken path into an answer that does not tell an agent
// whether the other project is private.
func pathError(err error, path string) error {
	const uniqueViolation = "23505"

	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == uniqueViolation {
		return &task.Error{
			Kind:    task.Conflict,
			Message: "the project path " + path + " is not available",
			Hint:    "Use the project if it is in: tasks projects --archived. If not, use another name",
		}
	}

	if _, ok := errors.AsType[*task.Error](err); ok {
		return err
	}

	return fmt.Errorf("write the project: %w", err)
}

// EditProject changes a project. Archiving or moving it does the same to
// every project below it.
func (s *Store) EditProject(
	ctx context.Context,
	v task.Viewer,
	path string,
	p task.ProjectPatch,
) (task.Project, error) {
	var out task.Project

	if err := p.Validate(); err != nil {
		return out, err
	}

	err := s.write(ctx, v, func(w work) error {
		n, err := w.tree.find(path)
		if err != nil {
			return err
		}

		target := path
		if p.Path.Set {
			target = p.Path.Value
		}

		parentPath, slug := split(target)

		if v.Role != task.Owner {
			if err := agentMayEditProject(n, target, p); err != nil {
				return err
			}
		}

		if strings.HasPrefix(target, path+"/") {
			return &task.Error{
				Kind:    task.Invalid,
				Message: "a project cannot be below itself",
				Hint:    "Give a path that does not start with " + path + "/",
			}
		}

		parent, err := w.parent(parentPath)
		if err != nil {
			return err
		}

		if err := w.checkParent(target, parent, p); err != nil {
			return err
		}

		// Out of a private project, the move alone would show it to agents.
		moved := deref(n.parentID) != parent.id
		if moved && n.private && !p.Visibility.Set {
			p.Visibility = task.Some(task.Private)
		}

		d, err := w.editDocket(n, parent, p)
		if err != nil {
			return err
		}

		err = w.keepBlockers(ctx, func() error {
			if err := w.updateProject(ctx, n, parent, slug, p); err != nil {
				return err
			}

			return w.moveToDocket(ctx, n, d)
		})
		if err != nil {
			return pathError(err, target)
		}

		if err := w.checkDockets(ctx); err != nil {
			return err
		}

		out, err = w.project(ctx, target)

		return err
	})

	return out, err
}

// agentMayEditProject keeps an agent from a change of who sees a project, and
// from one that also reaches a project that it does not see.
func agentMayEditProject(n *node, target string, p task.ProjectPatch) error {
	if p.Visibility.Set && p.Visibility.Value != task.Agents {
		return visibilityError()
	}

	archives := p.Archived.Set && p.Archived.Value != n.archivedAt
	if n.hides && (archives || target != n.path || p.Docket.Set) {
		return &task.Error{
			Kind:    task.Forbidden,
			Message: "an agent cannot move, archive or restore " + n.path,
			Hint:    "Ask the user to do it",
		}
	}

	return nil
}

// checkParent refuses a value that the project above would overrule.
func (w work) checkParent(target string, parent *node, p task.ProjectPatch) error {
	if p.Visibility.Set {
		if err := checkVisibility(p.Visibility.Value, parent); err != nil {
			return err
		}
	}

	if p.Archived.Set && !p.Archived.Value && parent.archived {
		a := w.tree.archivedAt(parent.path)

		return archivedError(a, target+" stays archived, because "+a.path+" is archived")
	}

	return nil
}

func (w work) updateProject(
	ctx context.Context,
	n, parent *node,
	slug string,
	p task.ProjectPatch,
) error {
	_, err := w.Exec(ctx, `
		UPDATE tasks.projects SET
			parent_id   = $2::bigint,
			slug        = $3,
			name        = COALESCE($4::text, name),
			description = COALESCE($5::text, description),
			task_order  = COALESCE($6::text, task_order),
			visibility  = COALESCE($7::text, visibility),
			archived_at = CASE
				WHEN $8::boolean IS NULL THEN archived_at
				WHEN $8::boolean THEN COALESCE(archived_at, now())
			END,
			updated_at  = now()
		WHERE id = $1::bigint`,
		n.id, parent.ref(), slug,
		arg(p.Name), arg(p.Description), arg(p.Order), arg(p.Visibility), arg(p.Archived))

	return err
}

// arg returns NULL for an absent field.
func arg[T any](o task.Opt[T]) any {
	if !o.Set || o.Null {
		return nil
	}

	return o.Value
}

// newDocket returns the docket of a new project: the docket of the project
// above, else the one that the request names, else Code. A project below
// another is in the docket of its top project.
func (w work) newDocket(parent *node, name string) (*docket, error) {
	if parent.id != 0 {
		d, err := w.docketOf(parent)
		if err != nil {
			return nil, err
		}

		if name != "" && name != d.name {
			return nil, belowDocket(parent.path, d.name)
		}

		return d, nil
	}

	if name == "" {
		return w.tree.defaultDocket()
	}

	return w.tree.docketNamed(name)
}

func belowDocket(parent, docket string) error {
	return &task.Error{
		Kind:    task.Invalid,
		Message: "a project below " + parent + " is in the docket " + docket + ", like the project above",
		Hint:    "Leave the docket out, or move the top project: tasks project edit TOP --docket NAME",
	}
}

// editDocket returns the docket that the project has after the edit: the one
// of the project above, or the one that a top project is given.
func (w work) editDocket(n, parent *node, p task.ProjectPatch) (*docket, error) {
	name := ""
	if p.Docket.Set {
		name = p.Docket.Value
	}

	if parent.id != 0 {
		return w.newDocket(parent, name)
	}

	if name != "" {
		return w.tree.docketNamed(name)
	}

	return w.docketOf(n)
}

// moveToDocket puts a project and every project below it in a docket.
func (w work) moveToDocket(ctx context.Context, n *node, d *docket) error {
	_, err := w.Exec(ctx, `
		WITH RECURSIVE below(id) AS (
			SELECT $1::bigint
			UNION
			SELECT p.id FROM tasks.projects p JOIN below ON p.parent_id = below.id
		)
		UPDATE tasks.projects SET docket_id = $2::bigint
		WHERE id IN (SELECT id FROM below) AND docket_id IS DISTINCT FROM $2::bigint`, n.id, d.id)
	if err != nil {
		return fmt.Errorf("move the project to the docket: %w", err)
	}

	return nil
}
