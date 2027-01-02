package store

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/dmikalova/tasks/internal/task"
)

// irow is an initiative with the columns that the store needs to change it.
type irow struct {
	task.Initiative
	docketID int64
	focusID  *int64
	tier     *int
}

// initiatives reads the initiatives of the viewer that the query picks. An
// agent sees the ones with a focus project that it sees.
func (w work) initiatives(ctx context.Context, g *graph, cond string, args ...any) ([]irow, error) {
	args = append(slices.Clone(args), w.tree.ids(), w.viewer.Account)
	ids, account := "$"+strconv.Itoa(len(args)-1), "$"+strconv.Itoa(len(args))

	rows, err := w.Query(ctx, `
		SELECT n.id, n.docket_id, n.title, n.body, n.focus_project_id, n.tier, n.status, n.source,
		       n.created_at, n.updated_at, n.closed_at
		FROM tasks.initiatives n
		WHERE `+cond+` AND `+w.seenInitiative("n", ids, account)+`
		ORDER BY n.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("read the initiatives: %w", err)
	}

	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (irow, error) {
		var r irow

		err := row.Scan(&r.Number, &r.docketID, &r.Title, &r.Body, &r.focusID, &r.tier,
			&r.Status, &r.Source, &r.CreatedAt, &r.UpdatedAt, &r.ClosedAt)

		return r, err
	})
	if err != nil {
		return nil, fmt.Errorf("read the initiatives: %w", err)
	}

	for i := range out {
		r := &out[i]
		r.ID = task.InitiativeID(r.Number)
		r.Docket = w.tree.docketName(&r.docketID)
		r.Tier = task.ReserveName

		if r.tier != nil {
			r.Tier = task.TierName(*r.tier)
		}

		if r.focusID != nil {
			r.Focus = w.tree.byID[*r.focusID].path
		}
	}

	w.countTasks(g, out)

	return out, nil
}

// countTasks sets the counts of the tasks of each initiative.
func (w work) countTasks(g *graph, ins []irow) {
	byNumber := map[int64]*irow{}
	for i := range ins {
		byNumber[ins[i].Number] = &ins[i]
	}

	for n := range g.tasks {
		r := byNumber[g.initiativeOf(n)]
		if r == nil {
			continue
		}

		if g.tasks[n].open {
			r.Open++
		}

		if g.tasks[n].done {
			r.Done++
		}
	}
}

// initiative returns one initiative, or the same error for one that does not
// exist and one that the viewer must not see.
func (w work) initiative(ctx context.Context, number int64) (irow, error) {
	g, err := w.graph(ctx)
	if err != nil {
		return irow{}, err
	}

	found, err := w.initiatives(ctx, g, "n.id = $1::bigint", number)
	if err != nil {
		return irow{}, err
	}

	if len(found) == 0 {
		return irow{}, task.NoInitiative(number)
	}

	return found[0], nil
}

// initiativeIn checks an initiative ID of a request, and returns its number.
// The empty ID is no initiative. The initiative must be in the docket.
func (w work) initiativeIn(ctx context.Context, id string, d *docket) (*int64, error) {
	if id == "" {
		return nil, nil
	}

	number, _ := task.ParseInitiativeID(id)

	n, err := w.initiative(ctx, number)
	if err != nil {
		return nil, err
	}

	if n.docketID != d.id {
		return nil, &task.Error{
			Kind:    task.Invalid,
			Message: n.ID + " is in the docket " + n.Docket + ", and the task is in " + d.name,
			Hint:    "Use an initiative of " + d.name + ": tasks initiatives --docket " + d.name,
		}
	}

	return &number, nil
}

// mustSee checks that the viewer sees an entry.
func (w work) mustSee(ctx context.Context, e task.Entry) error {
	var err error

	if e.Initiative {
		_, err = w.initiative(ctx, e.Number)
	} else {
		_, err = w.task(ctx, e.Number)
	}

	return err
}

func entryNotFound(e task.Entry) error {
	if e.Initiative {
		return task.NoInitiative(e.Number)
	}

	return task.NoTask(e.Number)
}

// focus returns the project of an initiative. It must be in the docket.
func (w work) focus(path string, d *docket) (*node, error) {
	n, err := w.tree.find(path)
	if err != nil {
		return nil, err
	}

	pd, err := w.docketOf(n)
	if err != nil {
		return nil, err
	}

	if pd.id != d.id {
		return nil, &task.Error{
			Kind:    task.Invalid,
			Message: "the project " + path + " is in the docket " + pd.name + ", and the initiative is in " + d.name,
			Hint:    "Use a project of " + d.name + ": tasks projects",
		}
	}

	return n, nil
}

// Initiatives lists the open initiatives of the viewer, or all of them, in
// the order of their docket: by docket, tier and order. The docket is a name,
// or "" for every docket.
func (s *Store) Initiatives(
	ctx context.Context,
	v task.Viewer,
	docket string,
	all bool,
) ([]task.Initiative, error) {
	out := []task.Initiative{}

	err := s.read(ctx, v, func(w work) error {
		g, err := w.graph(ctx)
		if err != nil {
			return err
		}

		cond, args := "true", []any{}

		if docket != "" {
			d, err := w.tree.docketNamed(docket)
			if err != nil {
				return err
			}

			cond, args = "n.docket_id = $1::bigint", []any{d.id}
		}

		if !all {
			cond += " AND n.status = 'open'"
		}

		rows, err := w.initiatives(ctx, g, cond, args...)
		if err != nil {
			return err
		}

		slices.SortStableFunc(rows, func(a, b irow) int {
			return compareInitiatives(g, a, b)
		})

		for _, r := range rows {
			out = append(out, r.Initiative)
		}

		return nil
	})

	return out, err
}

func compareInitiatives(g *graph, a, b irow) int {
	ka, kb := initiativeKey(g, a), initiativeKey(g, b)

	return ka.compare(kb)
}

func initiativeKey(g *graph, r irow) sortKey {
	tier := task.Reserve
	if r.tier != nil {
		tier = *r.tier
	}

	return sortKey{
		docket: r.docketID, rank: task.TierRank(tier), entryOrd: g.inits[r.Number].ord,
		entryKind: kindInitiative, entryID: r.Number,
	}
}

// Initiative returns an initiative with its tasks in order.
func (s *Store) Initiative(
	ctx context.Context,
	v task.Viewer,
	number int64,
) (task.Initiative, error) {
	var out task.Initiative

	err := s.read(ctx, v, func(w work) error {
		r, err := w.initiative(ctx, number)
		if err != nil {
			return err
		}

		out = r.Initiative

		out.Tasks, err = w.initiativeTasks(ctx, number)

		return err
	})

	return out, err
}

// initiativeTasks lists the tasks of an initiative, subtasks included, in
// order.
func (w work) initiativeTasks(ctx context.Context, number int64) ([]task.Task, error) {
	g, err := w.graph(ctx)
	if err != nil {
		return nil, err
	}

	var q query

	rows, err := w.tasks(ctx, g, q, false)
	if err != nil {
		return nil, err
	}

	all := slices.DeleteFunc(plain(rows), func(t task.Task) bool {
		return g.initiativeOf(t.Number) != number
	})
	g.sort(all)

	return all, nil
}

// AddInitiative adds an initiative. Only the user does.
func (s *Store) AddInitiative(
	ctx context.Context,
	v task.Viewer,
	req task.NewInitiative,
) (task.Initiative, error) {
	var out task.Initiative

	if err := ownerOnly(v, "add an initiative"); err != nil {
		return out, err
	}

	if err := req.Validate(); err != nil {
		return out, err
	}

	if req.Source == "" {
		req.Source = string(v.Role)
	}

	err := s.write(ctx, v, func(w work) error {
		d, err := w.tree.docketNamed(req.Docket)
		if err != nil {
			return err
		}

		var focus *int64

		if req.Focus != "" {
			n, err := w.focus(req.Focus, d)
			if err != nil {
				return err
			}

			focus = &n.id
		}

		var tier *int

		if req.Tier != "" {
			t, _ := task.ParseTier(req.Tier)
			tier = &t
		}

		if err := checkTier(tier, d); err != nil {
			return err
		}

		var number int64

		err = w.QueryRow(ctx, `
			INSERT INTO tasks.initiatives
				(owner, docket_id, title, body, focus_project_id, tier, source, ord)
			VALUES ($1, $2, $3, $4, $5::bigint, $6::smallint, $7, `+
			fmt.Sprintf(backOfQueue, "$1::text", "$1::text")+`)
			RETURNING id`,
			v.Account, d.id, req.Title, req.Body, focus, tier, req.Source).Scan(&number)
		if err != nil {
			return fmt.Errorf("add the initiative: %w", err)
		}

		r, err := w.initiative(ctx, number)
		out = r.Initiative

		return err
	})

	return out, err
}

// EditInitiative changes an initiative. An agent changes only the tier and
// the order of the ones that it sees. The user changes the rest.
func (s *Store) EditInitiative(
	ctx context.Context,
	v task.Viewer,
	number int64,
	p task.InitiativePatch,
) (task.Initiative, error) {
	var out task.Initiative

	if err := p.Validate(); err != nil {
		return out, err
	}

	err := s.write(ctx, v, func(w work) error {
		old, err := w.initiative(ctx, number)
		if err != nil {
			return err
		}

		if p.Title.Set || p.Body.Set || p.Focus.Set || p.Status.Set {
			if err := ownerOnly(
				v,
				"change the title, the text, the focus or the status of an initiative",
			); err != nil {
				return err
			}
		}

		if err := w.changeInitiative(ctx, old, p); err != nil {
			return err
		}

		r, err := w.initiative(ctx, number)
		out = r.Initiative

		return err
	})

	return out, err
}

func (w work) changeInitiative(ctx context.Context, old irow, p task.InitiativePatch) error {
	d := w.tree.docketByID(old.docketID)

	focus := old.focusID

	if p.Focus.Set {
		focus = nil

		if !p.Focus.Null {
			n, err := w.focus(p.Focus.Value, d)
			if err != nil {
				return err
			}

			focus = &n.id
		}
	}

	tier := old.tier

	set, t, err := task.ResolveTier(p.Tier)
	if err != nil {
		return err
	}

	if set {
		tier = t
	}

	if err := checkTier(tier, d); err != nil {
		return err
	}

	var ord *float64

	self := task.Entry{Initiative: true, Number: old.Number}

	for _, o := range []struct {
		field task.Opt[string]
		after bool
	}{{p.Before, false}, {p.After, true}} {
		if !o.field.Set {
			continue
		}

		target, _ := task.ParseEntry(o.field.Value)

		v, err := w.placeOrd(ctx, self, target, o.after)
		if err != nil {
			return err
		}

		ord = &v
	}

	status := old.Status
	if p.Status.Set {
		status = p.Status.Value
	}

	_, err = w.Exec(ctx, `
		UPDATE tasks.initiatives SET
			title            = COALESCE($2::text, title),
			body             = COALESCE($3::text, body),
			focus_project_id = $4::bigint,
			tier             = $5::smallint,
			status           = $6,
			closed_at        = CASE WHEN $6 = 'open' THEN NULL ELSE COALESCE(closed_at, now()) END,
			ord              = COALESCE($7::float8, ord),
			updated_at       = now()
		WHERE id = $1::bigint`,
		old.Number, arg(p.Title), arg(p.Body), focus, tier, status, ord)
	if err != nil {
		return fmt.Errorf("change the initiative: %w", err)
	}

	return w.checkDockets(ctx)
}
