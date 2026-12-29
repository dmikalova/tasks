package store

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/dmikalova/tasks/internal/task"
)

// NameMilestone sets the title and the description of a milestone.
func (s *Store) NameMilestone(
	ctx context.Context,
	v task.Viewer,
	m task.MilestoneText,
) (task.Milestone, error) {
	var out task.Milestone

	if err := m.Validate(); err != nil {
		return out, err
	}

	err := s.write(ctx, v, func(w work) error {
		n, err := w.tree.find(m.Project)
		if err != nil {
			return err
		}

		_, err = w.Exec(ctx, `
			INSERT INTO tasks.milestones AS m (project_id, number, title, description)
			VALUES ($1, $2, COALESCE($3::text, ''), COALESCE($4::text, ''))
			ON CONFLICT (project_id, number) DO UPDATE SET
				title       = COALESCE($3::text, m.title),
				description = COALESCE($4::text, m.description),
				updated_at  = now()`,
			n.id, m.Number, arg(m.Title), arg(m.Description))
		if err != nil {
			return fmt.Errorf("write the milestone: %w", err)
		}

		all, err := w.milestones(ctx, n)
		if err != nil {
			return err
		}

		i := slices.IndexFunc(all, func(x task.Milestone) bool { return x.Number == m.Number })
		out = all[i]

		return nil
	})

	return out, err
}

// Milestones lists the milestones of a project by number. Each one includes
// the milestones with the same number of the projects below it.
func (s *Store) Milestones(
	ctx context.Context,
	v task.Viewer,
	path string,
) ([]task.Milestone, error) {
	var out []task.Milestone

	err := s.read(ctx, v, func(w work) error {
		n, err := w.tree.find(path)
		if err != nil {
			return err
		}

		out, err = w.milestones(ctx, n)

		return err
	})

	return out, err
}

// OwnMilestones returns the milestones of each project by path, without the
// projects below it.
func (s *Store) OwnMilestones(
	ctx context.Context,
	v task.Viewer,
) (map[string][]task.Milestone, error) {
	out := map[string][]task.Milestone{}

	err := s.read(ctx, v, func(w work) error {
		own, err := w.ownMilestones(ctx, w.tree.ids())
		for _, m := range own {
			out[m.Project] = append(out[m.Project], m)
		}

		return err
	})

	return out, err
}

// ownMilestones reads the milestones of each project of scope by number,
// then by project. A milestone has a text, an item or both.
func (w work) ownMilestones(ctx context.Context, scope []int64) ([]task.Milestone, error) {
	rows, err := w.Query(ctx, `
		SELECT COALESCE(m.project_id, c.project_id), COALESCE(m.number, c.milestone),
		       COALESCE(m.title, ''), COALESCE(m.description, ''),
		       COALESCE(c.open, 0), COALESCE(c.done, 0)
		FROM (SELECT * FROM tasks.milestones WHERE project_id = ANY($1::bigint[])) m
		FULL JOIN (
			SELECT project_id, milestone,
			       count(*) FILTER (WHERE closed_at IS NULL) AS open,
			       count(*) FILTER (WHERE status = 'done') AS done
			FROM tasks.items
			WHERE project_id = ANY($1::bigint[]) AND milestone IS NOT NULL
			GROUP BY project_id, milestone
		) c ON c.project_id = m.project_id AND c.milestone = m.number`, scope)
	if err != nil {
		return nil, fmt.Errorf("read the milestones: %w", err)
	}

	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (task.Milestone, error) {
		var (
			m  task.Milestone
			id int64
		)

		if err := row.Scan(&id, &m.Number, &m.Title, &m.Description, &m.Open, &m.Done); err != nil {
			return m, err
		}

		m.Project = w.tree.byID[id].path

		return m, nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the milestones: %w", err)
	}

	slices.SortFunc(out, func(a, b task.Milestone) int {
		return cmp.Or(cmp.Compare(a.Number, b.Number), cmp.Compare(a.Project, b.Project))
	})

	return out, nil
}

func (w work) milestones(ctx context.Context, root *node) ([]task.Milestone, error) {
	scope, err := w.tree.scope(root.path)
	if err != nil {
		return nil, err
	}

	own, err := w.ownMilestones(ctx, scope)
	if err != nil {
		return nil, err
	}

	out := []task.Milestone{}

	for _, m := range own {
		if len(out) == 0 || out[len(out)-1].Number != m.Number {
			out = append(out, task.Milestone{Project: root.path, Number: m.Number})
		}

		sum := &out[len(out)-1]
		if m.Project == root.path {
			sum.Title, sum.Description = m.Title, m.Description
		}

		sum.Open += m.Open
		sum.Done += m.Done
		sum.Parts = append(sum.Parts, task.MilestonePart{
			Project: m.Project, Title: m.Title, Open: m.Open, Done: m.Done,
		})
	}

	return out, nil
}
