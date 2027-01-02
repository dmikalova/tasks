package store

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/dmikalova/tasks/internal/task"
)

// seen returns the condition that a row of a table with a project and a
// source is visible to the viewer: it is in a visible project, or it has no
// project and the viewer is the owner or the source is the agent. An agent
// does not see the words of the user that have no project, because the
// private projects are the only place that says who sees a task.
//
// ids and account are the placeholders of the visible projects and of the
// account, such as "$3". The condition names the account, so a task without a
// project cannot come from another one.
func (w work) seen(alias, ids, account string) string {
	in := "COALESCE(" + alias + ".project_id = ANY(" + ids + "::bigint[]), false)"
	none := alias + ".project_id IS NULL AND " + alias + ".owner = " + account + "::text"

	if w.viewer.Role != task.Owner {
		none += " AND " + alias + ".source = 'agent'"
	}

	return "(" + in + " OR (" + none + "))"
}

// seenInitiative is the condition that an initiative is visible: the owner
// sees all of them, an agent the ones with a visible focus project.
func (w work) seenInitiative(alias, ids, account string) string {
	own := alias + ".owner = " + account + "::text"
	if w.viewer.Role == task.Owner {
		return "(" + own + " AND cardinality(" + ids + "::bigint[]) >= 0)"
	}

	return "(" + own + " AND " + alias + ".focus_project_id = ANY(" + ids + "::bigint[]))"
}

// gtask is the part of a task that the order needs.
type gtask struct {
	number int64
	parent *int64
	tier   *int
	ord    float64
	init   *int64
	docket int64
	open   bool
	done   bool
}

// ginit is the part of an initiative that the order needs.
type ginit struct {
	id     int64
	tier   *int
	ord    float64
	docket int64
	open   bool
}

// graph holds every task and initiative that the viewer sees. The tier and
// the order of a task come from its neighbours, so they are computed here, on
// the loaded rows, and not in SQL.
type graph struct {
	tasks map[int64]*gtask
	inits map[int64]*ginit
}

func (w work) graph(ctx context.Context) (*graph, error) {
	g := &graph{tasks: map[int64]*gtask{}, inits: map[int64]*ginit{}}

	rows, err := w.Query(ctx, `
		SELECT i.number, i.parent, i.tier, i.ord, i.initiative_id,
		       COALESCE(p.docket_id, i.docket_id), i.closed_at IS NULL, i.status = 'done'
		FROM tasks.items i LEFT JOIN tasks.projects p ON p.id = i.project_id
		WHERE `+w.seen("i", "$1", "$2"), w.tree.ids(), w.viewer.Account)
	if err != nil {
		return nil, fmt.Errorf("read the order: %w", err)
	}

	tasks, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*gtask, error) {
		var (
			t      gtask
			docket *int64
		)

		err := row.Scan(&t.number, &t.parent, &t.tier, &t.ord, &t.init, &docket, &t.open, &t.done)
		t.docket = deref(docket)

		return &t, err
	})
	if err != nil {
		return nil, fmt.Errorf("read the order: %w", err)
	}

	for _, t := range tasks {
		g.tasks[t.number] = t
	}

	rows, err = w.Query(ctx, `
		SELECT n.id, n.tier, n.ord, n.docket_id, n.status = 'open'
		FROM tasks.initiatives n WHERE `+w.seenInitiative("n", "$1", "$2"),
		w.tree.ids(), w.viewer.Account)
	if err != nil {
		return nil, fmt.Errorf("read the order: %w", err)
	}

	inits, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*ginit, error) {
		var n ginit

		err := row.Scan(&n.id, &n.tier, &n.ord, &n.docket, &n.open)

		return &n, err
	})
	if err != nil {
		return nil, fmt.Errorf("read the order: %w", err)
	}

	for _, n := range inits {
		g.inits[n.id] = n
	}

	return g, nil
}

// chain returns the task and its ancestors that the viewer sees, the task
// first. A cycle cannot exist, but the length stops a broken row.
func (g *graph) chain(number int64) []*gtask {
	var out []*gtask

	for t := g.tasks[number]; t != nil && len(out) < len(g.tasks)+1; {
		out = append(out, t)

		if t.parent == nil {
			break
		}

		t = g.tasks[*t.parent]
	}

	return out
}

// sortKey orders the tasks of a docket (ADR 0003).
type sortKey struct {
	docket int64
	rank   int
	// entry is the node where the tier comes from, with its order.
	entryOrd  float64
	entryKind int
	entryID   int64
	// below has the orders from the entry down to the task.
	below  []float64
	number int64
}

const (
	kindInitiative = iota
	kindTask
)

func (k sortKey) compare(o sortKey) int {
	return cmp.Or(
		cmp.Compare(k.docket, o.docket),
		cmp.Compare(k.rank, o.rank),
		cmp.Compare(k.entryOrd, o.entryOrd),
		cmp.Compare(k.entryKind, o.entryKind),
		cmp.Compare(k.entryID, o.entryID),
		slices.Compare(k.below, o.below),
		cmp.Compare(k.number, o.number),
	)
}

// resolved is the tier of a task and its place in the order.
type resolved struct {
	tier int
	key  sortKey
}

// resolve finds the effective tier of a task: its own, else the nearest
// ancestor's, else the tier of its initiative (its own, else the nearest
// ancestor's), else the Reserve. The entry of the task is the node that the
// tier comes from. Without a tier, an initiative is the entry, and without
// an initiative the top task is.
func (g *graph) resolve(number int64) resolved {
	chain := g.chain(number)
	out := resolved{key: sortKey{number: number}}

	if len(chain) == 0 {
		out.tier = task.Reserve
		out.key.rank = task.TierRank(task.Reserve)

		return out
	}

	out.key.docket = chain[0].docket

	// below lists the orders of chain[from], down to the task.
	below := func(from int) []float64 {
		var o []float64

		for i := from; i >= 0; i-- {
			o = append(o, chain[i].ord)
		}

		return o
	}

	setTask := func(i int, tier int) {
		out.tier = tier
		out.key.entryKind, out.key.entryID, out.key.entryOrd = kindTask, chain[i].number, chain[i].ord
		out.key.below = below(i - 1)
	}

	for i, t := range chain {
		if t.tier != nil {
			setTask(i, *t.tier)
			out.key.rank = task.TierRank(out.tier)

			return out
		}
	}

	for i, t := range chain {
		if t.init == nil {
			continue
		}

		n := g.inits[*t.init]
		if n == nil {
			continue
		}

		out.tier = task.Reserve
		if n.tier != nil {
			out.tier = *n.tier
		}

		out.key.entryKind, out.key.entryID, out.key.entryOrd = kindInitiative, n.id, n.ord
		out.key.below = below(i)
		out.key.rank = task.TierRank(out.tier)

		return out
	}

	setTask(len(chain)-1, task.Reserve)
	out.key.rank = task.TierRank(task.Reserve)

	return out
}

// initiativeOf returns the initiative of a task: its own, else the nearest
// ancestor's, or 0.
func (g *graph) initiativeOf(number int64) int64 {
	for _, t := range g.chain(number) {
		if t.init != nil && g.inits[*t.init] != nil {
			return *t.init
		}
	}

	return 0
}

// root returns the top task of a task that the viewer sees.
func (g *graph) root(number int64) int64 {
	chain := g.chain(number)
	if len(chain) == 0 {
		return number
	}

	return chain[len(chain)-1].number
}

// sort puts the tasks in the order of their docket: by docket, tier, entry
// and the order below the entry.
func (g *graph) sort(ts []task.Task) {
	keys := make(map[int64]sortKey, len(ts))
	for _, t := range ts {
		keys[t.Number] = g.resolve(t.Number).key
	}

	slices.SortFunc(ts, func(a, b task.Task) int { return keys[a.Number].compare(keys[b.Number]) })
}

// entryOrd is the place that before and after name: the orders of all the
// entries of the owner, including the ones that the viewer does not see, in
// order. A task or an initiative is an entry.
type entryOrd struct {
	entry task.Entry
	ord   float64
}

func (w work) entries(ctx context.Context) ([]entryOrd, error) {
	rows, err := w.Query(ctx, `
		SELECT false, id, ord FROM tasks.initiatives WHERE owner = $1
		UNION ALL
		SELECT true, number, ord FROM tasks.items WHERE owner = $1
		ORDER BY 3, 1, 2`, w.viewer.Account)
	if err != nil {
		return nil, fmt.Errorf("read the order: %w", err)
	}

	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (entryOrd, error) {
		var (
			e    entryOrd
			isTk bool
		)

		err := row.Scan(&isTk, &e.entry.Number, &e.ord)
		e.entry.Initiative = !isTk

		return e, err
	})
	if err != nil {
		return nil, fmt.Errorf("read the order: %w", err)
	}

	return out, nil
}

// backOfQueue is the order of a new entry: after all the others.
const backOfQueue = `(SELECT COALESCE(max(o), 0) + 1 FROM (
	SELECT ord AS o FROM tasks.items WHERE owner = %s
	UNION ALL SELECT ord FROM tasks.initiatives WHERE owner = %s) AS x)`

// placeOrd returns the order that puts self just before or after the entry
// target, between it and its neighbour. Without a neighbour, it is one
// step away.
func (w work) placeOrd(
	ctx context.Context,
	self, target task.Entry,
	after bool,
) (float64, error) {
	if self == target {
		return 0, &task.Error{
			Kind:    task.Invalid,
			Message: self.String() + " cannot go before or after itself",
			Hint:    "Name another task or initiative",
		}
	}

	if err := w.mustSee(ctx, target); err != nil {
		return 0, err
	}

	all, err := w.entries(ctx)
	if err != nil {
		return 0, err
	}

	all = slices.DeleteFunc(all, func(e entryOrd) bool { return e.entry == self })

	i := slices.IndexFunc(all, func(e entryOrd) bool { return e.entry == target })
	if i < 0 {
		return 0, entryNotFound(target)
	}

	at := all[i].ord

	switch {
	case after && i+1 < len(all):
		return (at + all[i+1].ord) / 2, nil
	case after:
		return at + 1, nil
	case i > 0:
		return (all[i-1].ord + at) / 2, nil
	default:
		return at - 1, nil
	}
}
