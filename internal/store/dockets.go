package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/dmikalova/tasks/internal/task"
)

// ownerOnly refuses an agent. The user creates and changes dockets and
// initiatives, and closes tiers (ADR 0003).
func ownerOnly(v task.Viewer, what string) error {
	if v.Role == task.Owner {
		return nil
	}

	return &task.Error{
		Kind:    task.Forbidden,
		Message: "an agent cannot " + what,
		Hint:    "Ask the user to do it",
	}
}

// Dockets lists the dockets in the order that they were made, with the counts
// of each tier for what the viewer sees. The first call of an account makes
// the default dockets.
func (s *Store) Dockets(ctx context.Context, v task.Viewer) ([]task.Docket, error) {
	var out []task.Docket

	err := s.write(ctx, v, func(w work) error {
		var err error

		out, err = w.dockets(ctx)

		return err
	})

	return out, err
}

func (w work) dockets(ctx context.Context) ([]task.Docket, error) {
	g, err := w.graph(ctx)
	if err != nil {
		return nil, err
	}

	byID := map[int64]*task.Docket{}
	out := make([]task.Docket, len(w.tree.dockets))

	for i, d := range w.tree.dockets {
		out[i] = task.Docket{
			Name:   d.name,
			Tiers:  task.TierNames(d.tiers),
			Counts: map[string]task.Count{},
		}

		for _, name := range out[i].Tiers {
			out[i].Counts[name] = task.Count{}
		}

		byID[d.id] = &out[i]
	}

	for _, t := range g.tasks {
		if d := byID[t.docket]; d != nil {
			name := task.TierName(g.resolve(t.number).tier)
			c := d.Counts[name]

			if t.open {
				c.Open++
			}

			if t.done {
				c.Done++
			}

			d.Counts[name] = c
		}
	}

	for _, n := range g.inits {
		if d := byID[n.docket]; d != nil && n.open {
			tier := task.Reserve
			if n.tier != nil {
				tier = *n.tier
			}

			c := d.Counts[task.TierName(tier)]
			c.Initiatives++
			d.Counts[task.TierName(tier)] = c
		}
	}

	return out, nil
}

// docketView returns one docket by name.
func (w work) docketView(ctx context.Context, name string) (task.Docket, error) {
	all, err := w.dockets(ctx)
	if err != nil {
		return task.Docket{}, err
	}

	for _, d := range all {
		if d.Name == name {
			return d, nil
		}
	}

	return task.Docket{}, task.NoDocket(name)
}

// nameTaken turns a taken name into a conflict.
func nameTaken(err error, name string) error {
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23505" {
		return &task.Error{
			Kind:    task.Conflict,
			Message: "the docket " + strconv.Quote(name) + " exists",
			Hint:    "Use another name, or see the dockets with: tasks dockets",
		}
	}

	return fmt.Errorf("write the docket: %w", err)
}

// AddDocket adds a docket with the default number of tiers.
func (s *Store) AddDocket(
	ctx context.Context,
	v task.Viewer,
	req task.NewDocket,
) (task.Docket, error) {
	var out task.Docket

	if err := ownerOnly(v, "add a docket"); err != nil {
		return out, err
	}

	if err := req.Validate(); err != nil {
		return out, err
	}

	err := s.write(ctx, v, func(w work) error {
		_, err := w.Exec(ctx, `
			INSERT INTO tasks.dockets (owner, name, tiers) VALUES ($1, $2, $3)`,
			v.Account, req.Name, task.DefaultTiers)
		if err != nil {
			return nameTaken(err, req.Name)
		}

		if w.tree, err = loadTree(ctx, w.Tx, v); err != nil {
			return err
		}

		out, err = w.docketView(ctx, req.Name)

		return err
	})

	return out, err
}

// EditDocket renames a docket or changes its number of tiers. It refuses
// fewer tiers than an entry uses.
func (s *Store) EditDocket(
	ctx context.Context,
	v task.Viewer,
	name string,
	p task.DocketPatch,
) (task.Docket, error) {
	var out task.Docket

	if err := ownerOnly(v, "change a docket"); err != nil {
		return out, err
	}

	if err := p.Validate(); err != nil {
		return out, err
	}

	err := s.write(ctx, v, func(w work) error {
		d, err := w.tree.docketNamed(name)
		if err != nil {
			return err
		}

		if p.Tiers.Set {
			if err := w.checkTiers(ctx, d, p.Tiers.Value); err != nil {
				return err
			}
		}

		_, err = w.Exec(ctx, `
			UPDATE tasks.dockets SET name = COALESCE($2::text, name), tiers = COALESCE($3::smallint, tiers)
			WHERE id = $1::bigint`, d.id, arg(p.Name), arg(p.Tiers))
		if err != nil {
			return nameTaken(err, p.Name.Value)
		}

		if w.tree, err = loadTree(ctx, w.Tx, v); err != nil {
			return err
		}

		out, err = w.docketView(ctx, cmpName(p.Name, name))

		return err
	})

	return out, err
}

func cmpName(p task.Opt[string], name string) string {
	if p.Set {
		return p.Value
	}

	return name
}

// entriesOf is the SQL over the tasks and the initiatives of a docket with an
// own tier. The parameters are the account and the docket.
const entriesOf = `
	SELECT false AS task, n.id AS id, n.tier AS tier, n.ord AS ord
	FROM tasks.initiatives n WHERE n.owner = $1 AND n.docket_id = $2 AND n.tier IS NOT NULL
	UNION ALL
	SELECT true, i.number, i.tier, i.ord
	FROM tasks.items i LEFT JOIN tasks.projects p ON p.id = i.project_id
	WHERE i.owner = $1 AND COALESCE(p.docket_id, i.docket_id) = $2 AND i.tier IS NOT NULL`

// checkTiers refuses a number of tiers below a tier that an entry uses.
func (w work) checkTiers(ctx context.Context, d *docket, tiers int) error {
	var used int

	err := w.QueryRow(ctx, `SELECT COALESCE(max(tier), 0) FROM (`+entriesOf+`) e`,
		w.viewer.Account, d.id).Scan(&used)
	if err != nil {
		return fmt.Errorf("read the tiers: %w", err)
	}

	if used > tiers {
		return &task.Error{
			Kind: task.Conflict,
			Message: "an entry of " + d.name + " is in tier " + task.TierName(
				used,
			) + ", above the " + strconv.Itoa(
				tiers,
			) + " tiers",
			Hint: "Move the entries of tier " + task.TierName(
				used,
			) + " first, or close a tier: tasks tier close " + d.name,
		}
	}

	return nil
}

// CloseTier closes tier A of a docket. The entries of A go to B and keep their
// order, above the entries that were in B. The letters move up: the old B is
// the new A, and the docket has one tier less. Only the user closes a tier.
func (s *Store) CloseTier(ctx context.Context, v task.Viewer, name string) (task.Docket, error) {
	var out task.Docket

	if err := ownerOnly(v, "close a tier"); err != nil {
		return out, err
	}

	err := s.write(ctx, v, func(w work) error {
		d, err := w.tree.docketNamed(name)
		if err != nil {
			return err
		}

		if d.tiers < 2 {
			return &task.Error{
				Kind:    task.Invalid,
				Message: "the docket " + d.name + " has one tier, and a docket needs one",
				Hint:    "Add a tier first: tasks docket edit " + d.name + " --tiers 2",
			}
		}

		if err := w.closeTier(ctx, d); err != nil {
			return err
		}

		if w.tree, err = loadTree(ctx, w.Tx, v); err != nil {
			return err
		}

		out, err = w.docketView(ctx, name)

		return err
	})

	return out, err
}

// closeTier moves the entries of tier A to B, above the ones in B, then moves
// each tier up by one. The entries of A and the old B are then in the new A,
// the ones of A first.
func (w work) closeTier(ctx context.Context, d *docket) error {
	// The shift puts the highest order of A just before the lowest order of
	// the entries in B.
	var shift *float64

	err := w.QueryRow(ctx, `
		SELECT (SELECT max(ord) FROM (`+entriesOf+`) a WHERE a.tier = 1)
		     - (SELECT min(ord) FROM (`+entriesOf+`) b WHERE b.tier = 2) + 1`,
		w.viewer.Account, d.id).Scan(&shift)
	if err != nil {
		return fmt.Errorf("read the order: %w", err)
	}

	for _, table := range []struct{ sql string }{
		{`UPDATE tasks.initiatives n SET
			ord = CASE WHEN n.tier = 1 THEN n.ord - COALESCE($3::float8, 0) ELSE n.ord END,
			tier = CASE WHEN n.tier >= 2 THEN n.tier - 1 ELSE n.tier END, updated_at = now()
		  WHERE n.owner = $1 AND n.docket_id = $2 AND n.tier IS NOT NULL`},
		{`UPDATE tasks.items i SET
			ord = CASE WHEN i.tier = 1 THEN i.ord - COALESCE($3::float8, 0) ELSE i.ord END,
			tier = CASE WHEN i.tier >= 2 THEN i.tier - 1 ELSE i.tier END, updated_at = now()
		  WHERE i.owner = $1 AND i.tier IS NOT NULL
		    AND COALESCE((SELECT p.docket_id FROM tasks.projects p WHERE p.id = i.project_id),
		                 i.docket_id) = $2`},
	} {
		if _, err := w.Exec(ctx, table.sql, w.viewer.Account, d.id, shift); err != nil {
			return fmt.Errorf("close the tier: %w", err)
		}
	}

	_, err = w.Exec(ctx, `UPDATE tasks.dockets SET tiers = tiers - 1 WHERE id = $1`, d.id)
	if err != nil {
		return fmt.Errorf("close the tier: %w", err)
	}

	return nil
}

// checkDockets refuses a state where a task is in another docket than its
// initiative, an initiative is in another docket than its focus project, or
// a tier is above the tiers of the docket. A move of a task or a project can
// cause each one.
func (w work) checkDockets(ctx context.Context) error {
	var (
		number int64
		kind   string
	)

	rows, err := w.Query(ctx, `
		SELECT i.number, 'initiative'
		FROM tasks.items i JOIN tasks.initiatives n ON n.id = i.initiative_id
		LEFT JOIN tasks.projects p ON p.id = i.project_id
		WHERE i.owner = $1 AND n.docket_id <> COALESCE(p.docket_id, i.docket_id)
		UNION ALL
		SELECT i.number, 'tier'
		FROM tasks.items i LEFT JOIN tasks.projects p ON p.id = i.project_id
		JOIN tasks.dockets d ON d.id = COALESCE(p.docket_id, i.docket_id)
		WHERE i.owner = $1 AND i.tier > d.tiers
		UNION ALL
		SELECT 0, 'focus'
		FROM tasks.initiatives n JOIN tasks.projects p ON p.id = n.focus_project_id
		WHERE n.owner = $1 AND p.docket_id <> n.docket_id
		LIMIT 1`, w.viewer.Account)
	if err != nil {
		return fmt.Errorf("check the dockets: %w", err)
	}

	defer rows.Close()

	if !rows.Next() {
		return rows.Err()
	}

	if err := rows.Scan(&number, &kind); err != nil {
		return fmt.Errorf("check the dockets: %w", err)
	}

	id := task.ID(number)

	switch kind {
	case "initiative":
		return &task.Error{
			Kind:    task.Conflict,
			Message: id + " would be in another docket than its initiative",
			Hint:    "Take the initiative off the task first: tasks edit " + id + " --initiative none",
		}
	case "tier":
		return &task.Error{
			Kind:    task.Conflict,
			Message: id + " has a tier that the docket does not have",
			Hint:    "Clear the tier first: tasks edit " + id + " --tier none",
		}
	default:
		return &task.Error{
			Kind:    task.Conflict,
			Message: "an initiative would be in another docket than its focus project",
			Hint:    "Change the focus of the initiative first: tasks initiatives --all",
		}
	}
}
