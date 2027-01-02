package store

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/dmikalova/tasks/internal/task"
)

// The number of tasks in a list.
const (
	defaultLimit = 200
	maxLimit     = 1000
)

// query is a SELECT of tasks with its arguments.
type query struct {
	where []string
	args  []any
}

// add adds a condition. Each %s of cond is the value.
func (q *query) add(cond string, value any) {
	q.args = append(q.args, value)
	q.where = append(q.where, strings.ReplaceAll(cond, "%s", "$"+strconv.Itoa(len(q.args))))
}

// trow is a task with the columns that the store needs to change it.
type trow struct {
	task.Task
	// projectID is nil for a task without a project.
	projectID *int64
	// ownDocket is the docket_id column: set only without a project.
	ownDocket *int64
	// docketID is the docket of the project, or the own one.
	docketID int64
	parentID *int64
	tier     *int
	initID   *int64
}

// tasks reads the tasks that q picks, and the viewer sees, by number. It names
// the body only with body. g gives the effective tiers.
func (w work) tasks(ctx context.Context, g *graph, q query, body bool) ([]trow, error) {
	column := `''`
	if body {
		column = `i.body`
	}

	args := append(slices.Clone(q.args), w.tree.ids(), w.viewer.Account)
	ids, account := "$"+strconv.Itoa(len(args)-1), "$"+strconv.Itoa(len(args))
	where := append(slices.Clone(q.where), w.seen("i", ids, account))

	rows, err := w.Query(ctx, `
		SELECT i.number, i.project_id, i.docket_id, COALESCE(p.docket_id, i.docket_id),
		       i.title, `+column+`, i.status, i.source, i.tier, i.initiative_id,
		       i.created_at, i.updated_at, i.started_at, i.closed_at,
		       ARRAY(
		           SELECT b.blocker FROM tasks.item_blockers b
		           JOIN tasks.items x ON x.number = b.blocker
		           WHERE b.item = i.number AND x.closed_at IS NULL
		             AND `+w.seen("x", ids, account)+`
		           ORDER BY b.blocker
		       ),
		       i.parent, sub.open, sub.closed,
		       (i.parent IS NULL OR EXISTS (
		           SELECT FROM tasks.items q WHERE q.number = i.parent AND `+w.seen("q", ids, account)+`))
		FROM tasks.items i
		LEFT JOIN tasks.projects p ON p.id = i.project_id
		CROSS JOIN LATERAL (
		    SELECT count(*) FILTER (WHERE s.closed_at IS NULL) AS open,
		           count(s.closed_at) AS closed
		    FROM tasks.items s WHERE s.parent = i.number
		          AND `+w.seen("s", ids, account)+`
		) sub
		WHERE `+strings.Join(where, " AND ")+` ORDER BY i.number`, args...)
	if err != nil {
		return nil, fmt.Errorf("read the tasks: %w", err)
	}

	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (trow, error) {
		return w.scanTask(g, row)
	})
	if err != nil {
		return nil, fmt.Errorf("read the tasks: %w", err)
	}

	return out, nil
}

func (w work) scanTask(g *graph, row pgx.CollectableRow) (trow, error) {
	var (
		r          trow
		docket     *int64
		blockers   []int64
		parentSeen bool
	)

	err := row.Scan(&r.Number, &r.projectID, &r.ownDocket, &docket, &r.Title, &r.Body,
		&r.Status, &r.Source, &r.tier, &r.initID, &r.CreatedAt, &r.UpdatedAt, &r.StartedAt,
		&r.ClosedAt, &blockers, &r.parentID, &r.OpenSubtasks, &r.ClosedSubtasks, &parentSeen)
	if err != nil {
		return r, err
	}

	r.docketID = deref(docket)
	r.ID = task.ID(r.Number)
	r.Docket = w.tree.docketName(docket)

	if r.projectID != nil {
		r.Project = w.tree.byID[*r.projectID].path
	}

	if r.tier != nil {
		name := task.TierName(*r.tier)
		r.Tier = &name
	}

	if r.initID != nil && g.inits[*r.initID] != nil {
		id := task.InitiativeID(*r.initID)
		r.Initiative = &id
	}

	r.EffectiveTier = task.TierName(g.resolve(r.Number).tier)

	if r.parentID != nil && parentSeen {
		r.Parent = task.ID(*r.parentID)
	}

	r.OpenBlockers = make([]string, 0, len(blockers))

	for _, b := range blockers {
		r.OpenBlockers = append(r.OpenBlockers, task.ID(b))
	}

	return r, nil
}

// task returns one task, or the same error for a task that does not exist
// and one that the viewer must not see.
func (w work) task(ctx context.Context, number int64) (trow, error) {
	g, err := w.graph(ctx)
	if err != nil {
		return trow{}, err
	}

	var q query

	q.add("i.number = %s", number)

	found, err := w.tasks(ctx, g, q, true)
	if err != nil {
		return trow{}, err
	}

	if len(found) == 0 {
		return trow{}, task.NoTask(number)
	}

	return found[0], nil
}

// plain returns the tasks without the columns of the store.
func plain(rows []trow) []task.Task {
	out := make([]task.Task, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Task)
	}

	return out
}

// Tasks lists the tasks that match the filter, in the order of their docket.
func (s *Store) Tasks(
	ctx context.Context,
	v task.Viewer,
	f task.Filter,
) (task.List, error) {
	out := task.List{Tasks: []task.Task{}}

	if err := f.Validate(); err != nil {
		return out, err
	}

	if f.Limit <= 0 {
		f.Limit = defaultLimit
	}

	err := s.read(ctx, v, func(w work) error {
		g, err := w.graph(ctx)
		if err != nil {
			return err
		}

		q, err := w.filterQuery(f)
		if err != nil {
			return err
		}

		rows, err := w.tasks(ctx, g, q, false)
		if err != nil {
			return err
		}

		all := plain(rows)

		all = slices.DeleteFunc(all, func(t task.Task) bool { return !matches(g, f, t) })
		g.sort(all)

		out.Total = len(all)
		out.Tasks = window(all, f.Offset, min(f.Limit, maxLimit))

		return nil
	})

	return out, err
}

// window returns a part of a list.
func window(all []task.Task, offset, limit int) []task.Task {
	offset = min(max(offset, 0), len(all))

	return all[offset:min(offset+limit, len(all))]
}

// matches applies the parts of the filter that the order decides: the
// effective tier and the initiative of a task.
func matches(g *graph, f task.Filter, t task.Task) bool {
	if f.Tier != "" {
		want, _ := task.ParseTier(f.Tier)
		if t.EffectiveTier != task.TierName(want) {
			return false
		}
	}

	if f.Initiative != "" {
		n, _ := task.ParseInitiativeID(f.Initiative)
		if g.initiativeOf(t.Number) != n {
			return false
		}
	}

	return true
}

// filterQuery is the SQL part of the filter. No project means the tasks of the
// projects that are not archived, and the tasks without a project.
func (w work) filterQuery(f task.Filter) (query, error) {
	var q query

	scope, err := w.tree.scope(f.Project)
	if err != nil {
		return q, err
	}

	if f.Project != "" {
		q.add("i.project_id = ANY(%s::bigint[])", scope)
	} else {
		q.add("(i.project_id = ANY(%s::bigint[]) OR i.project_id IS NULL)", scope)
	}

	if f.Docket != "" {
		d, err := w.tree.docketNamed(f.Docket)
		if err != nil {
			return q, err
		}

		q.add("COALESCE(p.docket_id, i.docket_id) = %s", d.id)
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

	return q, nil
}

// Next returns what waits for the user, what is in work, and the top tasks
// that nothing blocks, in the order of the docket (ADR 0003). A task that is
// ready at any depth stands for its top task, once. The dockets come in the
// order of their IDs. With a project that has the order random, the top tasks
// come in a random order.
func (s *Store) Next(
	ctx context.Context,
	v task.Viewer,
	project, docket string,
	limit int,
) (task.Next, error) {
	out := task.Next{Waiting: []task.Task{}, Active: []task.Task{}, Next: []task.Task{}}

	err := s.read(ctx, v, func(w work) error {
		g, err := w.graph(ctx)
		if err != nil {
			return err
		}

		q, err := w.filterQuery(task.Filter{Project: project, Docket: docket, Open: true})
		if err != nil {
			return err
		}

		rows, err := w.tasks(ctx, g, q, false)
		if err != nil {
			return err
		}

		open := plain(rows)
		g.sort(open)

		random := false
		if n := w.tree.byPath[project]; n != nil {
			random = n.order == task.OrderRandom
		}

		byNumber := map[int64]task.Task{}
		for _, t := range open {
			byNumber[t.Number] = t
		}

		var candidates []task.Task

		for _, t := range open {
			switch {
			case t.Status == task.StatusWaiting:
				out.Waiting = append(out.Waiting, t)
			case t.Status == task.StatusActive || t.Status == task.StatusInReview:
				out.Active = append(out.Active, t)
			case t.Status == task.StatusReady && len(t.OpenBlockers) == 0:
				candidates = append(candidates, t)
			}
		}

		if random {
			rand.Shuffle(len(candidates), func(i, j int) {
				candidates[i], candidates[j] = candidates[j], candidates[i]
			})
		}

		out.Next = tops(g, byNumber, candidates, limit)

		return nil
	})

	return out, err
}

// tops maps the candidates to their top tasks, once each, keeping the order.
// A top task that is not ready, or has a blocker, is not offered: the work on
// it is not next.
func tops(g *graph, open map[int64]task.Task, candidates []task.Task, limit int) []task.Task {
	out := []task.Task{}
	seen := map[int64]bool{}

	for _, c := range candidates {
		top, ok := open[g.root(c.Number)]
		if !ok {
			top = c
		}

		if seen[top.Number] || len(top.OpenBlockers) > 0 || top.Status != task.StatusReady {
			continue
		}

		seen[top.Number] = true

		if len(out) < limit {
			out = append(out, top)
		}
	}

	return out
}

// Task returns a task with its notes, refs, blockers and costs.
func (s *Store) Task(ctx context.Context, v task.Viewer, number int64) (task.Detail, error) {
	var out task.Detail

	err := s.read(ctx, v, func(w work) error {
		r, err := w.task(ctx, number)
		if err != nil {
			return err
		}

		out.Task = r.Task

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

// links reads the visible tasks in the column want whose other end is number.
func (w work) links(ctx context.Context, want, have string, number int64, out *[]task.Brief) error {
	return w.briefs(ctx, out, `
		SELECT x.number, x.project_id, x.title, x.status
		FROM tasks.item_blockers b JOIN tasks.items x ON x.number = b.`+want+`
		WHERE b.`+have+` = $1 AND `+w.seen("x", "$2", "$3")+`
		ORDER BY x.number`, number, w.tree.ids(), w.viewer.Account)
}

// briefs reads the number, the project, the title and the status of tasks.
func (w work) briefs(ctx context.Context, out *[]task.Brief, sql string, args ...any) error {
	rows, err := w.Query(ctx, sql, args...)
	if err != nil {
		return fmt.Errorf("read the linked tasks: %w", err)
	}

	*out, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (task.Brief, error) {
		var (
			b       task.Brief
			id      int64
			project *int64
		)

		if err := row.Scan(&id, &project, &b.Title, &b.Status); err != nil {
			return b, err
		}

		b.ID = task.ID(id)

		if project != nil {
			b.Project = w.tree.byID[*project].path
		}

		return b, nil
	})
	if err != nil {
		return fmt.Errorf("read the linked tasks: %w", err)
	}

	return nil
}

// spot is the place of a task: a project, or a docket of its own.
type spot struct {
	project *node
	docket  *docket
}

// projectID and docketColumn give the values of the two columns.
func (p spot) projectID() *int64 {
	if p.project == nil {
		return nil
	}

	return &p.project.id
}

func (p spot) docketColumn() *int64 {
	if p.project != nil {
		return nil
	}

	return &p.docket.id
}

// spotOf returns the place of a task row.
func (w work) spotOf(r trow) (spot, error) {
	if r.projectID == nil {
		d := w.tree.docketByID(r.docketID)
		if d == nil {
			return spot{}, fmt.Errorf("the docket of %s is not known", r.ID)
		}

		return spot{docket: d}, nil
	}

	n := w.tree.byID[*r.projectID]

	d, err := w.docketOf(n)
	if err != nil {
		return spot{}, err
	}

	return spot{project: n, docket: d}, nil
}

// docketOf returns the docket of a project. A project of the first model
// that the startup migration has not reached has none, and takes the default.
func (w work) docketOf(n *node) (*docket, error) {
	if n.docketID != nil {
		if d := w.tree.docketByID(*n.docketID); d != nil {
			return d, nil
		}
	}

	return w.tree.defaultDocket()
}

// placeNew returns the place of a new task that has no parent.
func (w work) placeNew(req task.NewTask) (spot, error) {
	if req.Project != "" {
		n, err := w.target(req.Project)
		if err != nil {
			return spot{}, err
		}

		d, err := w.docketOf(n)

		return spot{project: n, docket: d}, err
	}

	d, err := w.tree.docketNamed(req.Docket)

	return spot{docket: d}, err
}

// checkTier refuses a tier that the docket does not have.
func checkTier(tier *int, d *docket) error {
	if tier != nil && *tier > d.tiers {
		return task.TooHigh(*tier, d.tiers, d.name)
	}

	return nil
}

// agentSource makes the source of a task that an agent adds without a
// project: the agent would not see a task of the user, so the source is the
// agent.
func agentSource(v task.Viewer, p spot, source string) (string, error) {
	if v.Role == task.Owner || p.project != nil || source == task.SourceAgent {
		return source, nil
	}

	return "", &task.Error{
		Kind:    task.Forbidden,
		Message: "an agent adds a task without a project only with the source agent",
		Hint:    "Leave source out, or give a project",
	}
}

// AddTask adds a task.
func (s *Store) AddTask(ctx context.Context, v task.Viewer, req task.NewTask) (task.Task, error) {
	var out task.Task

	if err := req.Validate(); err != nil {
		return out, err
	}

	if req.Status == "" {
		req.Status = task.StatusIdea
	}

	if req.Source == "" {
		req.Source = string(v.Role)
	}

	err := s.write(ctx, v, func(w work) error {
		var (
			p      spot
			parent *int64
		)

		if req.Parent != "" {
			par, err := w.newParent(ctx, req.Parent, nil)
			if err != nil {
				return err
			}

			if task.Closed(par.Status) && !task.Closed(req.Status) {
				return closedParent(par.ID, par.Status)
			}

			if p, err = w.spotOf(par); err != nil {
				return err
			}

			parent = &par.Number
		} else {
			var err error
			if p, err = w.placeNew(req); err != nil {
				return err
			}
		}

		source, err := agentSource(v, p, req.Source)
		if err != nil {
			return err
		}

		var tier *int

		if req.Tier != "" {
			t, _ := task.ParseTier(req.Tier)
			tier = &t
		}

		if err := checkTier(tier, p.docket); err != nil {
			return err
		}

		initiative, err := w.initiativeIn(ctx, req.Initiative, p.docket)
		if err != nil {
			return err
		}

		var number int64

		err = w.QueryRow(
			ctx,
			`
			INSERT INTO tasks.items
				(project_id, docket_id, title, body, status, source, started_at, closed_at,
				 parent, owner, tier, initiative_id, ord)
			VALUES ($1::bigint, $2::bigint, $3, $4, $5, $6,
				CASE WHEN $7::boolean THEN now() END,
				CASE WHEN $8::boolean THEN now() END, $9::bigint, $10,
				$11::smallint, $12::bigint, `+fmt.Sprintf(backOfQueue, "$10::text", "$10::text")+`)
			RETURNING number`,
			p.projectID(),
			p.docketColumn(),
			req.Title,
			req.Body,
			req.Status,
			source,
			req.Status == task.StatusActive,
			task.Closed(req.Status),
			parent,
			v.Account,
			tier,
			initiative,
		).Scan(&number)
		if err != nil {
			return fmt.Errorf("add the task: %w", err)
		}

		r, err := w.task(ctx, number)
		out = r.Task

		return err
	})

	return out, err
}

// target returns the project that a task goes into.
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

// EditTask changes a task. With IfStatus it changes only a task that has this
// status now.
func (s *Store) EditTask(
	ctx context.Context,
	v task.Viewer,
	number int64,
	p task.Patch,
) (task.Task, error) {
	var out task.Task

	if err := p.Validate(); err != nil {
		return out, err
	}

	err := s.write(ctx, v, func(w work) error {
		old, err := w.task(ctx, number)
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
			if err := agentMayEdit(old.Task, p); err != nil {
				return err
			}
		}

		ch, err := w.plan(ctx, old, p)
		if err != nil {
			return err
		}

		err = w.keepBlockers(ctx, func() error {
			if err := w.updateTask(ctx, old, ch, p); err != nil {
				return err
			}

			if ch.moved {
				return w.moveDescendants(ctx, number, ch.place)
			}

			return nil
		})
		if err != nil {
			return err
		}

		if err := w.checkDockets(ctx); err != nil {
			return err
		}

		r, err := w.task(ctx, number)
		out = r.Task

		return err
	})

	return out, err
}

// agentMayEdit keeps the words of the user as they are.
func agentMayEdit(old task.Task, p task.Patch) error {
	if p.Source.Set && p.Source.Value != old.Source {
		return &task.Error{
			Kind:    task.Forbidden,
			Message: "an agent cannot change the source of a task",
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

// change is what an edit does to the columns that the patch does not name
// one by one.
type change struct {
	status string
	parent *int64
	place  spot
	moved  bool
	// tier is the tier after the patch.
	tier *int
	// initiative is the initiative after the patch.
	initiative *int64
	// ord is the new order, or nil to keep it.
	ord *float64
}

// plan works out the change of a patch, and refuses the ones that break a
// rule of the model.
func (w work) plan(ctx context.Context, old trow, p task.Patch) (change, error) {
	ch := change{status: old.Status, parent: old.parentID, tier: old.tier, initiative: old.initID}
	if p.Status.Set {
		ch.status = p.Status.Value
	}

	if task.Closed(ch.status) && old.OpenSubtasks > 0 {
		return ch, openSubtasks(old.Task)
	}

	if task.Closed(ch.status) {
		if err := w.hiddenOpenSubtask(ctx, old); err != nil {
			return ch, err
		}
	}

	if p.Parent.Set {
		ch.parent = nil

		if !p.Parent.Null {
			n, _ := task.ParseID(p.Parent.Value)
			ch.parent = &n
		}
	}

	var err error

	if ch.place, err = w.spotOf(old); err != nil {
		return ch, err
	}

	if ch.parent != nil {
		err = w.placeInParent(ctx, old, p, &ch)
	} else {
		err = w.placeAlone(old, p, &ch)
	}

	if err != nil {
		return ch, err
	}

	ch.moved = deref(ch.place.projectID()) != deref(old.projectID) ||
		deref(ch.place.docketColumn()) != deref(old.ownDocket)

	return ch, w.plantTree(ctx, old, p, &ch)
}

// placeInParent puts a subtask where its top task is.
func (w work) placeInParent(ctx context.Context, old trow, p task.Patch, ch *change) error {
	// The viewer cannot see the parent: the subtask stays where it is.
	if !p.Parent.Set && old.parentID != nil && old.Parent == "" {
		if p.Project.Set || p.Docket.Set {
			return &task.Error{
				Kind:    task.Invalid,
				Message: old.ID + " is a subtask, so it stays where its top task is",
				Hint:    "Ask the user to move it",
			}
		}

		return nil
	}

	parent, err := w.newParent(ctx, task.ID(*ch.parent), &old)
	if err != nil {
		return err
	}

	if task.Closed(parent.Status) && !task.Closed(ch.status) {
		return closedParent(parent.ID, parent.Status)
	}

	if !p.Parent.Set && (p.Project.Set || p.Docket.Set) {
		return &task.Error{
			Kind:    task.Invalid,
			Message: old.ID + " is a subtask, so it stays where " + old.Parent + " is",
			Hint:    "Move " + old.Parent + ", or take it out first: tasks edit " + old.ID + " --parent none",
		}
	}

	ch.place, err = w.spotOf(parent)

	return err
}

// placeAlone puts a task that has no parent where the patch says.
func (w work) placeAlone(old trow, p task.Patch, ch *change) error {
	switch {
	case p.Project.Set && !p.Project.Null:
		if p.Project.Value == old.Project {
			return nil
		}

		n, err := w.target(p.Project.Value)
		if err != nil {
			return err
		}

		d, err := w.docketOf(n)
		ch.place = spot{project: n, docket: d}

		return err
	case p.Docket.Set && !p.Project.Set && old.projectID != nil:
		return &task.Error{
			Kind:    task.Invalid,
			Message: old.ID + " is in the project " + old.Project + ", so it has the docket of the project",
			Hint:    "Move it to another project: tasks edit " + old.ID + " --project PATH. Or take it out of the project: --project none --docket " + p.Docket.Value,
		}
	case p.Project.Set || p.Docket.Set:
		// A task without a project: the docket of the patch, or the one that
		// it has now.
		if p.Docket.Set {
			d, err := w.tree.docketNamed(p.Docket.Value)
			ch.place = spot{docket: d}

			return err
		}

		ch.place = spot{docket: ch.place.docket}
	}

	return nil
}

// plantTree checks and sets what depends on the place: the tier, the
// initiative and the order.
func (w work) plantTree(ctx context.Context, old trow, p task.Patch, ch *change) error {
	set, tier, err := task.ResolveTier(p.Tier)
	if err != nil {
		return err
	}

	if set {
		ch.tier = tier
	}

	if err := checkTier(ch.tier, ch.place.docket); err != nil {
		return err
	}

	if p.Initiative.Set {
		ch.initiative = nil

		if !p.Initiative.Null {
			if ch.initiative, err = w.initiativeIn(
				ctx,
				p.Initiative.Value,
				ch.place.docket,
			); err != nil {
				return err
			}
		}
	}

	self := task.Entry{Number: old.Number}

	for _, o := range []struct {
		field task.Opt[string]
		after bool
	}{{p.Before, false}, {p.After, true}} {
		if !o.field.Set {
			continue
		}

		target, _ := task.ParseEntry(o.field.Value)

		ord, err := w.placeOrd(ctx, self, target, o.after)
		if err != nil {
			return err
		}

		ch.ord = &ord
	}

	return nil
}

func (w work) updateTask(ctx context.Context, old trow, ch change, p task.Patch) error {
	_, err := w.Exec(ctx, `
		UPDATE tasks.items SET
			project_id    = $2::bigint,
			docket_id     = $3::bigint,
			title         = COALESCE($4::text, title),
			body          = COALESCE($5::text, body),
			status        = $6,
			source        = COALESCE($7::text, source),
			started_at    = CASE WHEN $8::boolean THEN COALESCE(started_at, now()) ELSE started_at END,
			closed_at     = CASE WHEN $9::boolean THEN COALESCE(closed_at, now()) END,
			parent        = $10::bigint,
			tier          = $11::smallint,
			initiative_id = $12::bigint,
			ord           = COALESCE($13::float8, ord),
			updated_at    = now()
		WHERE number = $1::bigint`,
		old.Number, ch.place.projectID(), ch.place.docketColumn(), arg(p.Title), arg(p.Body),
		ch.status, arg(p.Source), ch.status == task.StatusActive, task.Closed(ch.status),
		ch.parent, ch.tier, ch.initiative, ch.ord)
	if err != nil {
		return fmt.Errorf("change the task: %w", err)
	}

	return nil
}
