package store

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/dmikalova/tasks/internal/task"
)

// initiative adds an initiative as the owner.
func (f *fixture) initiative(title, docket, tier, focus string) task.Initiative {
	f.t.Helper()

	in, err := f.AddInitiative(f.t.Context(), f.user, task.NewInitiative{
		Title: title, Docket: docket, Tier: tier, Focus: focus,
	})
	if err != nil {
		f.t.Fatal(err)
	}

	return in
}

// listed returns the titles of the open tasks of the fixture, in the order of
// the docket.
func (f *fixture) listed(v task.Viewer, filter task.Filter) []string {
	f.t.Helper()

	filter.Open = true

	l, err := f.Tasks(f.t.Context(), v, filter)
	if err != nil {
		f.t.Fatal(err)
	}

	return titles(l.Tasks)
}

func (f *fixture) next(v task.Viewer, project, docket string) task.Next {
	f.t.Helper()

	n, err := f.Next(f.t.Context(), v, project, docket, 100)
	if err != nil {
		f.t.Fatal(err)
	}

	return n
}

func titles(ts []task.Task) []string {
	out := []string{}
	for _, t := range ts {
		out = append(out, t.Title)
	}

	return out
}

func expect(t *testing.T, what string, got, want []string) {
	t.Helper()

	if !slices.Equal(got, want) {
		t.Errorf("%s is %q, want %q", what, got, want)
	}
}

func TestTheNearestTierWins(t *testing.T) {
	f := open(t)
	top := f.add(task.NewTask{Title: "top"})
	sub := f.subtask(top, "sub")
	deep := f.subtask(sub, "deep")
	in := f.initiative("outcome", "Code", "c", f.top)

	tier := func(n int64) string { return f.detail(n).EffectiveTier }
	check := func(what, a, b, c string) {
		t.Helper()

		if got := []string{
			tier(top.Number),
			tier(sub.Number),
			tier(deep.Number),
		}; !slices.Equal(
			got,
			[]string{a, b, c},
		) {
			t.Errorf("%s: the tiers are %q, want %q", what, got, []string{a, b, c})
		}
	}

	check("no tier, no initiative", "Reserve", "Reserve", "Reserve")

	f.edit(top.Number, task.Patch{Initiative: task.Some(in.ID)})
	check("the initiative gives its tier", "C", "C", "C")

	f.edit(sub.Number, task.Patch{Tier: task.Some("b")})
	check("a subtask tier beats the initiative", "C", "B", "B")

	f.edit(top.Number, task.Patch{Tier: task.Some("a")})
	check("the tier of the top task beats the initiative", "A", "B", "B")

	f.edit(sub.Number, task.Patch{Tier: task.Null[string]()})
	check("the nearest ancestor with a tier", "A", "A", "A")

	f.edit(deep.Number, task.Patch{Tier: task.Some("reserve")})
	check("the Reserve is a tier", "A", "A", "Reserve")

	got := f.detail(deep.Number)
	if got.Tier == nil || *got.Tier != "Reserve" || got.Initiative != nil {
		t.Errorf("the own tier is %v and the own initiative %v", got.Tier, got.Initiative)
	}

	if d := f.detail(top.Number); d.Initiative == nil || *d.Initiative != in.ID {
		t.Errorf("the own initiative is %v", d.Initiative)
	}

	// An initiative without a tier is in the Reserve.
	other := f.add(task.NewTask{Title: "other"})
	none := f.initiative("no tier", "Code", "", f.top)
	f.edit(other.Number, task.Patch{Initiative: task.Some(none.ID)})

	if got := tier(other.Number); got != "Reserve" {
		t.Errorf("the tier under an initiative without one is %s", got)
	}
}

func TestTheOrderFollowsTheEntry(t *testing.T) {
	f := open(t)
	a := f.add(task.NewTask{Title: "a", Tier: "a"})
	f.add(task.NewTask{Title: "b", Tier: "a"})
	in := f.initiative("outcome", "Code", "a", f.top)
	c := f.add(task.NewTask{Title: "c", Tier: "a"})
	late := f.add(task.NewTask{Title: "late", Tier: "b"})

	// The tasks of an initiative have no tier of their own, and are made after
	// the others. They still sit at the place of the initiative.
	t1 := f.add(task.NewTask{Title: "in 1", Initiative: in.ID})
	t2 := f.add(task.NewTask{Title: "in 2", Initiative: in.ID})
	s1 := f.subtask(t1, "in 1 below")
	f.subtask(t2, "in 2 below")
	f.add(task.NewTask{Title: "reserve"})

	all := func() []string { return f.listed(f.agent, task.Filter{Project: f.top}) }

	expect(t, "the order", all(),
		[]string{"a", "b", "in 1", "in 1 below", "in 2", "in 2 below", "c", "late", "reserve"})

	// Before and after an entry. A task goes before an initiative, and an
	// initiative goes before a task.
	f.edit(c.Number, task.Patch{Before: task.Some(a.ID)})
	expect(t, "c before a", all()[:3], []string{"c", "a", "b"})

	f.edit(a.Number, task.Patch{After: task.Some(in.ID)})
	expect(
		t,
		"a after the initiative",
		all()[:7],
		[]string{"c", "b", "in 1", "in 1 below", "in 2", "in 2 below", "a"},
	)

	if _, err := f.EditInitiative(t.Context(), f.user, in.Number, task.InitiativePatch{
		Before: task.Some(c.ID),
	}); err != nil {
		t.Fatal(err)
	}

	expect(t, "the initiative before c", all()[:3], []string{"in 1", "in 1 below", "in 2"})

	// A task inside the initiative moves before its sibling.
	f.edit(t2.Number, task.Patch{Before: task.Some(t1.ID)})
	expect(t, "in 2 before in 1", all()[:4], []string{"in 2", "in 2 below", "in 1", "in 1 below"})

	// The order in a tier does not beat the tier.
	f.edit(late.Number, task.Patch{Before: task.Some(s1.ID)})

	if got := all(); got[len(got)-2] != "late" {
		t.Errorf("a tier B task is at %q", got)
	}

	for name, p := range map[string]task.Patch{
		"itself":  {Before: task.Some(a.ID)},
		"absent":  {After: task.Some("T-999999999")},
		"no init": {After: task.Some("I-999999999")},
	} {
		if name == "itself" {
			_, err := f.EditTask(t.Context(), f.agent, a.Number, p)
			want(t, err, task.Invalid)

			continue
		}

		_, err := f.EditTask(t.Context(), f.agent, a.Number, p)
		want(t, err, task.NotFound)
	}
}

func TestNextIsInTheOrderOfTheDocketAndShowsTopTasks(t *testing.T) {
	f := open(t)
	ready := task.StatusReady

	f.add(task.NewTask{Title: "a", Tier: "a", Status: ready})
	rB := f.add(task.NewTask{Title: "b", Tier: "b", Status: ready})
	leaf := f.add(task.NewTask{Title: "b leaf", Parent: rB.ID, Tier: "a", Status: ready})
	f.add(task.NewTask{Title: "b leaf 2", Parent: leaf.ID, Status: ready})
	f.add(task.NewTask{Title: "c", Tier: "a", Status: ready})
	f.add(task.NewTask{Title: "reserve", Status: ready})
	f.add(task.NewTask{Title: "an idea", Tier: "a"}) // an idea is never next
	f.add(task.NewTask{Title: "life", Docket: "Life", Tier: "a", Status: ready})

	blocker := f.add(task.NewTask{Title: "blocker", Tier: "c", Status: ready})
	blocked := f.add(task.NewTask{Title: "blocked", Tier: "a", Status: ready})

	if _, err := f.Block(t.Context(), f.agent, blocked.Number, blocker.Number); err != nil {
		t.Fatal(err)
	}

	f.add(task.NewTask{Title: "waits", Tier: "a", Status: task.StatusWaiting})
	f.add(task.NewTask{Title: "in work", Tier: "a", Status: task.StatusActive})
	f.add(task.NewTask{Title: "in review", Tier: "a", Status: task.StatusInReview})

	n := f.next(f.agent, f.top, "")

	// b has a leaf in tier A, made after a, so b stands at the place of its leaf.
	// The blocked task does not show, and its blocker is in tier C.
	expect(t, "next", titles(n.Next), []string{"a", "b", "c", "blocker", "reserve"})

	if got := titles(n.Waiting); !slices.Equal(got, []string{"waits"}) {
		t.Errorf("waiting is %q", got)
	}

	if got := titles(n.Active); !slices.Equal(got, []string{"in work", "in review"}) {
		t.Errorf("active is %q", got)
	}

	// No project: every docket, Code first, then Life.
	all := f.next(f.agent, "", "")
	if got := titles(all.Next); got[len(got)-1] != "life" || got[0] != "a" {
		t.Errorf("next over the dockets is %q", got)
	}

	if got := titles(f.next(f.agent, "", "Life").Next); !slices.Equal(got, []string{"life"}) {
		t.Errorf("next of Life is %q", got)
	}

	if _, err := f.Next(t.Context(), f.agent, "", "Nowhere", 1); err == nil {
		t.Error("an unknown docket has a next")
	}

	if got, _ := f.Next(t.Context(), f.agent, f.top, "", 2); len(got.Next) != 2 {
		t.Errorf("the limit of 2 gives %d tasks", len(got.Next))
	}

	f.edit(blocker.Number, task.Patch{Status: task.Some(task.StatusDone)})

	if got := titles(f.next(f.agent, f.top, "").Next); !slices.Contains(got, "blocked") {
		t.Errorf("after the blocker is done, next is %q", got)
	}
}

func TestARandomProjectShuffles(t *testing.T) {
	f := open(t)
	f.project(f.agent, f.top+"/chores")

	if _, err := f.EditProject(t.Context(), f.agent, f.top+"/chores",
		task.ProjectPatch{Order: task.Some(task.OrderRandom)}); err != nil {
		t.Fatal(err)
	}

	for i := range 6 {
		f.add(
			task.NewTask{
				Title:   string(rune('a' + i)),
				Project: f.top + "/chores",
				Status:  task.StatusReady,
			},
		)
	}

	seen := map[string]bool{}

	for range 30 {
		got := titles(f.next(f.agent, f.top+"/chores", "").Next)
		if len(got) != 6 {
			t.Fatalf("next has %q", got)
		}

		seen[string(append([]byte{}, got[0]+got[1]+got[2]...))] = true
	}

	if len(seen) < 2 {
		t.Error("a random project always gives the same order")
	}

	// Without the project, the order is the order of the docket.
	got := titles(f.next(f.agent, f.top, "").Next)
	if !slices.IsSorted(got) {
		t.Errorf("the ranked order is %q", got)
	}
}

func TestCloseATier(t *testing.T) {
	f := open(t)
	ctx := t.Context()

	b1 := f.add(task.NewTask{Title: "b1", Tier: "b"})
	a1 := f.add(task.NewTask{Title: "a1", Tier: "a"})
	c1 := f.add(task.NewTask{Title: "c1", Tier: "c"})
	a2 := f.add(task.NewTask{Title: "a2", Tier: "a"})
	b2 := f.add(task.NewTask{Title: "b2", Tier: "b"})
	f.add(task.NewTask{Title: "reserve"})
	sub := f.add(task.NewTask{Title: "c sub", Parent: b1.ID, Tier: "c"})
	inA := f.initiative("init a", "Code", "a", f.top)
	inB := f.initiative("init b", "Code", "b", f.top)
	inherits := f.add(task.NewTask{Title: "a inherits", Parent: a2.ID})
	done := f.add(task.NewTask{Title: "done in a", Tier: "a", Status: task.StatusDone})

	before := f.listed(f.agent, task.Filter{Project: f.top})
	expect(
		t,
		"before",
		before,
		[]string{"a1", "a2", "a inherits", "b1", "b2", "c1", "c sub", "reserve"},
	)

	_, err := f.CloseTier(ctx, f.agent, "Code")
	want(t, err, task.Forbidden)

	d, err := f.CloseTier(ctx, f.user, "Code")
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(d.Tiers, []string{"A", "B", "Reserve"}) {
		t.Errorf("the tiers are %v", d.Tiers)
	}

	if c := d.Counts["A"]; c.Open != 5 || c.Done != 1 || c.Initiatives != 2 {
		t.Errorf("the counts of A are %+v", c)
	}

	// The old A keeps its order and goes above the old B, though the old B
	// tasks were made first. The old C is the new B.
	expect(t, "after", f.listed(f.agent, task.Filter{Project: f.top}),
		[]string{"a1", "a2", "a inherits", "b1", "b2", "c1", "c sub", "reserve"})

	wantTier := map[int64]string{
		a1.Number: "A", a2.Number: "A", b1.Number: "A", b2.Number: "A", c1.Number: "B",
		sub.Number: "B", inherits.Number: "A", done.Number: "A",
	}
	for n, tier := range wantTier {
		if got := f.detail(n).EffectiveTier; got != tier {
			t.Errorf("%s is in tier %s, want %s", task.ID(n), got, tier)
		}
	}

	ins, err := f.Initiatives(ctx, f.user, "Code", false)
	if err != nil || len(ins) != 2 || ins[0].ID != inA.ID || ins[0].Tier != "A" ||
		ins[1].ID != inB.ID ||
		ins[1].Tier != "A" {
		t.Errorf("the initiatives are %+v, %v", ins, err)
	}

	// One tier is the least.
	if _, err := f.CloseTier(ctx, f.user, "Code"); err != nil {
		t.Fatal(err)
	}

	_, err = f.CloseTier(ctx, f.user, "Code")
	want(t, err, task.Invalid)

	_, err = f.CloseTier(ctx, f.user, "Nowhere")
	want(t, err, task.NotFound)
}

func TestTheTiersOfADocket(t *testing.T) {
	f := open(t)
	ctx := t.Context()

	ds, err := f.Dockets(ctx, f.agent)
	if err != nil {
		t.Fatal(err)
	}

	names := []string{}
	for _, d := range ds {
		names = append(names, d.Name)
	}

	expect(t, "the dockets", names, []string{"Code", "Life", "Work"})

	if !slices.Equal(ds[0].Tiers, []string{"A", "B", "C", "Reserve"}) {
		t.Errorf("the tiers are %v", ds[0].Tiers)
	}

	_, err = f.AddTask(ctx, f.agent, task.NewTask{Project: f.top, Title: "x", Tier: "d"})
	want(t, err, task.Invalid)

	_, err = f.EditDocket(ctx, f.agent, "Code", task.DocketPatch{Tiers: task.Some(4)})
	want(t, err, task.Forbidden)

	_, err = f.AddDocket(ctx, f.agent, task.NewDocket{Name: "Home"})
	want(t, err, task.Forbidden)

	d, err := f.EditDocket(ctx, f.user, "Code", task.DocketPatch{Tiers: task.Some(4)})
	if err != nil || len(d.Tiers) != 5 {
		t.Fatalf("the docket is %+v, %v", d, err)
	}

	it := f.add(task.NewTask{Title: "in D", Tier: "d"})
	in := f.initiative("in D", "Code", "d", f.top)

	_, err = f.EditDocket(ctx, f.user, "Code", task.DocketPatch{Tiers: task.Some(3)})
	want(t, err, task.Conflict)

	f.edit(it.Number, task.Patch{Tier: task.Some("a")})

	if _, err := f.EditInitiative(
		ctx,
		f.user,
		in.Number,
		task.InitiativePatch{Tier: task.Some("a")},
	); err != nil {
		t.Fatal(err)
	}

	if _, err := f.EditDocket(
		ctx,
		f.user,
		"Code",
		task.DocketPatch{Tiers: task.Some(3), Name: task.Some("Dev")},
	); err != nil {
		t.Fatal(err)
	}

	_, err = f.AddDocket(ctx, f.user, task.NewDocket{Name: "Dev"})
	want(t, err, task.Conflict)

	// A renamed default is not made again.
	if _, err := f.AddTask(ctx, f.agent, task.NewTask{Project: f.top, Title: "x"}); err != nil {
		t.Fatal(err)
	}

	if ds, _ := f.Dockets(ctx, f.agent); len(ds) != 3 || ds[0].Name != "Dev" {
		t.Errorf("the dockets are %+v", ds)
	}

	if _, err := f.AddDocket(ctx, f.user, task.NewDocket{Name: "Home"}); err != nil {
		t.Fatal(err)
	}
}

func TestAProjectIsInADocket(t *testing.T) {
	f := open(t)
	ctx := t.Context()

	life, err := f.AddProject(
		ctx,
		f.user,
		task.NewProject{Path: f.top + "-life", Docket: "Life", Order: "random"},
	)
	if err != nil || life.Docket != "Life" || life.Order != task.OrderRandom {
		t.Fatalf("the project is %+v, %v", life, err)
	}

	if p := f.project(f.agent, f.top+"/kid"); p.Docket != "Code" || p.Order != task.OrderRanked {
		t.Errorf("a new project is %+v", p)
	}

	if below := f.project(f.user, f.top+"-life/kid"); below.Docket != "Life" {
		t.Errorf("a project below is in %s", below.Docket)
	}

	_, err = f.AddProject(ctx, f.user, task.NewProject{Path: f.top + "-life/bad", Docket: "Work"})
	want(t, err, task.Invalid)

	_, err = f.AddProject(ctx, f.user, task.NewProject{Path: f.top + "-none", Docket: "Nowhere"})
	want(t, err, task.NotFound)

	_, err = f.EditProject(
		ctx,
		f.user,
		f.top+"-life/kid",
		task.ProjectPatch{Docket: task.Some("Work")},
	)
	want(t, err, task.Invalid)

	tk, err := f.AddTask(ctx, f.user, task.NewTask{Title: "below", Project: f.top + "-life/kid"})
	if err != nil {
		t.Fatal(err)
	}

	p, err := f.EditProject(
		ctx,
		f.user,
		f.top+"-life",
		task.ProjectPatch{Docket: task.Some("Work")},
	)
	if err != nil || p.Docket != "Work" {
		t.Fatalf("the moved project is %+v, %v", p, err)
	}

	if d := f.detailAs(f.user, tk.Number); d.Docket != "Work" {
		t.Errorf("the task below is in %s", d.Docket)
	}

	if ps, _ := f.Projects(ctx, f.user, false); !slices.ContainsFunc(ps, func(p task.Project) bool {
		return p.Path == f.top+"-life/kid" && p.Docket == "Work"
	}) {
		t.Errorf("the project below did not move: %+v", ps)
	}

	// A task of the project has an initiative of the docket. The project cannot
	// go to another docket while it does.
	in := f.initiative("work", "Work", "", "")
	f.edit2(f.user, tk.Number, task.Patch{Initiative: task.Some(in.ID)})

	_, err = f.EditProject(ctx, f.user, f.top+"-life", task.ProjectPatch{Docket: task.Some("Life")})
	want(t, err, task.Conflict)

	// A task cannot go to a project in another docket than its initiative.
	other := f.add(task.NewTask{Title: "other"})
	_, err = f.EditTask(ctx, f.agent, other.Number, task.Patch{Initiative: task.Some(in.ID)})
	want(t, err, task.NotFound)

	_, err = f.EditTask(ctx, f.user, other.Number, task.Patch{Initiative: task.Some(in.ID)})
	want(t, err, task.Invalid)

	// An initiative has a focus in its docket.
	_, err = f.AddInitiative(
		ctx,
		f.user,
		task.NewInitiative{Title: "x", Docket: "Code", Focus: f.top + "-life"},
	)
	want(t, err, task.Invalid)
}

func TestATaskWithoutAProjectIsAnIdea(t *testing.T) {
	f := open(t)
	ctx := t.Context()

	idea, err := f.AddTask(ctx, f.user, task.NewTask{Title: "call the bank", Docket: "Life"})
	if err != nil {
		t.Fatal(err)
	}

	if idea.Project != "" || idea.Docket != "Life" || idea.Status != task.StatusIdea ||
		idea.Source != task.SourceUser || idea.EffectiveTier != "Reserve" {
		t.Errorf("the idea is %+v", idea)
	}

	// It goes to a project, and back to a docket.
	moved := f.edit2(f.user, idea.Number, task.Patch{Project: task.Some(f.top)})
	if moved.Project != f.top || moved.Docket != "Code" {
		t.Errorf("the moved task is %+v", moved)
	}

	back := f.edit2(f.user, idea.Number, task.Patch{Project: task.Null[string]()})
	if back.Project != "" || back.Docket != "Code" {
		t.Errorf("the task that left is %+v", back)
	}

	back = f.edit2(f.user, idea.Number, task.Patch{Docket: task.Some("Work")})
	if back.Docket != "Work" {
		t.Errorf("the task in another docket is %+v", back)
	}

	_, err = f.EditTask(ctx, f.user, f.add(task.NewTask{Title: "in a project"}).Number,
		task.Patch{Docket: task.Some("Work")})
	want(t, err, task.Invalid)
}

func (f *fixture) edit2(v task.Viewer, number int64, p task.Patch) task.Task {
	f.t.Helper()

	it, err := f.EditTask(f.t.Context(), v, number, p)
	if err != nil {
		f.t.Fatal(err)
	}

	return it
}

func TestAPrivateTaskWithoutAProjectDoesNotExistForAnAgent(t *testing.T) {
	f := open(t)
	ctx := t.Context()

	mine, err := f.AddTask(ctx, f.user, task.NewTask{Title: "private idea", Docket: "Life"})
	if err != nil {
		t.Fatal(err)
	}

	theirs := f.add(task.NewTask{Title: "agent idea", Docket: "Life"})

	if theirs.Source != task.SourceAgent || theirs.Project != "" {
		t.Fatalf("the task of the agent is %+v", theirs)
	}

	_, err = f.AddTask(
		ctx,
		f.agent,
		task.NewTask{Title: "x", Docket: "Life", Source: task.SourceUser},
	)
	want(t, err, task.Forbidden)

	_, err = f.Task(ctx, f.agent, mine.Number)
	want(t, err, task.NotFound)

	_, err = f.EditTask(
		ctx,
		f.agent,
		mine.Number,
		task.Patch{Status: task.Some(task.StatusReady)},
	)
	want(t, err, task.NotFound)

	_, err = f.AddNote(ctx, f.agent, mine.Number, task.NewNote{Body: "x"})
	want(t, err, task.NotFound)

	_, err = f.Block(ctx, f.agent, theirs.Number, mine.Number)
	want(t, err, task.NotFound)

	_, err = f.AddTask(ctx, f.agent, task.NewTask{Title: "x", Parent: mine.ID})
	want(t, err, task.NotFound)

	_, err = f.EditTask(ctx, f.agent, theirs.Number, task.Patch{Before: task.Some(mine.ID)})
	want(t, err, task.NotFound)

	expect(
		t,
		"the list of the agent",
		f.listed(f.agent, task.Filter{Docket: "Life"}),
		[]string{"agent idea"},
	)
	expect(
		t,
		"the list of the owner",
		f.listed(f.user, task.Filter{Docket: "Life"}),
		[]string{"private idea", "agent idea"},
	)

	for _, v := range []task.Viewer{f.agent, f.user} {
		// An idea is never next.
		n := f.next(v, "", "Life")
		if len(n.Next) != 0 {
			t.Errorf("next for %s is %v", v.Role, titles(n.Next))
		}
	}

	ds, err := f.Dockets(ctx, f.agent)
	if err != nil || ds[1].Counts["Reserve"].Open != 1 {
		t.Errorf("the agent counts %+v, %v", ds[1], err)
	}

	if ds, _ := f.Dockets(ctx, f.user); ds[1].Counts["Reserve"].Open != 2 {
		t.Errorf("the owner counts %+v", ds[1])
	}

	// A task that the user wrote cannot block one that agents see.
	_, err = f.Block(ctx, f.user, theirs.Number, mine.Number)
	want(t, err, task.Invalid)

	// The owner can hide a task from the agent with the source.
	f.edit2(f.user, theirs.Number, task.Patch{Source: task.Some(task.SourceUser)})

	_, err = f.Task(ctx, f.agent, theirs.Number)
	want(t, err, task.NotFound)
}

func TestAnInitiativeIsSeenThroughItsFocus(t *testing.T) {
	f := open(t)
	ctx := t.Context()
	home := f.top + "-home"

	f.project(f.user, home)

	seen := f.initiative("seen", "Code", "a", f.top)
	hidden := f.initiative("hidden", "Code", "a", home)
	none := f.initiative("no focus", "Code", "a", "")

	list, err := f.Initiatives(ctx, f.agent, "", false)
	if err != nil || len(list) != 1 || list[0].ID != seen.ID || list[0].Focus != f.top {
		t.Errorf("the agent sees %+v, %v", list, err)
	}

	if list, _ := f.Initiatives(ctx, f.user, "", false); len(list) != 3 {
		t.Errorf("the owner sees %d initiatives", len(list))
	}

	for _, in := range []task.Initiative{hidden, none} {
		_, err := f.Initiative(ctx, f.agent, in.Number)
		want(t, err, task.NotFound)

		_, err = f.EditInitiative(
			ctx,
			f.agent,
			in.Number,
			task.InitiativePatch{Tier: task.Some("b")},
		)
		want(t, err, task.NotFound)

		_, err = f.AddTask(
			ctx,
			f.agent,
			task.NewTask{Title: "x", Project: f.top, Initiative: in.ID},
		)
		want(t, err, task.NotFound)
	}

	// An agent sets the tier and the order of what it sees, and nothing else.
	got, err := f.EditInitiative(
		ctx,
		f.agent,
		seen.Number,
		task.InitiativePatch{Tier: task.Some("b")},
	)
	if err != nil || got.Tier != "B" {
		t.Errorf("the agent set the tier: %+v, %v", got, err)
	}

	for _, p := range []task.InitiativePatch{
		{Title: task.Some("x")}, {Body: task.Some("x")}, {Status: task.Some("done")}, {Focus: task.Null[string]()},
	} {
		_, err = f.EditInitiative(ctx, f.agent, seen.Number, p)
		want(t, err, task.Forbidden)
	}

	_, err = f.AddInitiative(ctx, f.agent, task.NewInitiative{Title: "x", Docket: "Code"})
	want(t, err, task.Forbidden)

	// A task of the agent in the initiative is in the initiative's list, in
	// order.
	in := f.add(task.NewTask{Title: "part", Initiative: seen.ID})

	d, err := f.Initiative(ctx, f.agent, seen.Number)
	if err != nil || len(d.Tasks) != 1 || d.Tasks[0].ID != in.ID || d.Open != 1 {
		t.Errorf("the initiative is %+v, %v", d, err)
	}

	// A closed initiative shows only with all.
	if _, err := f.EditInitiative(
		ctx,
		f.user,
		none.Number,
		task.InitiativePatch{Status: task.Some("done")},
	); err != nil {
		t.Fatal(err)
	}

	if list, _ := f.Initiatives(ctx, f.user, "", false); len(list) != 2 {
		t.Errorf("the owner sees %d open initiatives", len(list))
	}

	if list, _ := f.Initiatives(
		ctx,
		f.user,
		"",
		true,
	); len(list) != 3 ||
		!slices.ContainsFunc(
			list,
			func(i task.Initiative) bool { return i.ID == none.ID && i.ClosedAt != nil },
		) {
		t.Errorf("the owner sees %+v with all", list)
	}
}

func TestASecondAccountSeesNoDocketOrInitiative(t *testing.T) {
	f := open(t)
	ctx := t.Context()
	in := f.initiative("mine", "Code", "a", f.top)
	idea := f.add(task.NewTask{Title: "idea", Docket: "Life"})
	_, user2 := f.second()

	ds, err := f.Dockets(ctx, user2)
	if err != nil || len(ds) != 3 {
		t.Fatalf("the second account has dockets %+v, %v", ds, err)
	}

	for _, d := range ds {
		for tier, c := range d.Counts {
			if c != (task.Count{}) {
				t.Errorf("the second account counts %+v in %s of %s", c, tier, d.Name)
			}
		}
	}

	if list, err := f.Initiatives(ctx, user2, "", true); err != nil || len(list) != 0 {
		t.Errorf("the second account sees initiatives %+v, %v", list, err)
	}

	_, err = f.Initiative(ctx, user2, in.Number)
	want(t, err, task.NotFound)

	_, err = f.EditInitiative(ctx, user2, in.Number, task.InitiativePatch{Tier: task.Some("b")})
	want(t, err, task.NotFound)

	_, err = f.Task(ctx, user2, idea.Number)
	want(t, err, task.NotFound)

	if l, _ := f.Tasks(ctx, user2, task.Filter{Docket: "Life"}); l.Total != 0 {
		t.Errorf("the second account lists %+v", l)
	}

	_, err = f.EditTask(ctx, user2, idea.Number, task.Patch{Before: task.Some(idea.ID)})
	want(t, err, task.NotFound)

	// It cannot order itself against the first account.
	mine, err := f.AddTask(ctx, user2, task.NewTask{Title: "own", Docket: "Life"})
	if err != nil {
		t.Fatal(err)
	}

	_, err = f.EditTask(ctx, user2, mine.Number, task.Patch{Before: task.Some(idea.ID)})
	want(t, err, task.NotFound)

	_, err = f.EditTask(ctx, user2, mine.Number, task.Patch{Initiative: task.Some(in.ID)})
	want(t, err, task.NotFound)

	_, err = f.CloseTier(ctx, user2, "Code")
	if err != nil {
		t.Fatal(err)
	}

	if d := f.detail(f.add(task.NewTask{Title: "after"}).Number); d.EffectiveTier != "Reserve" {
		t.Errorf("a close of the second account changed %+v", d)
	}

	if got, _ := f.Initiatives(ctx, f.user, "", false); len(got) != 1 || got[0].Tier != "A" {
		t.Errorf("a close of the second account changed %+v", got)
	}
}

func (f *fixture) detailAs(v task.Viewer, number int64) task.Detail {
	f.t.Helper()

	d, err := f.Task(f.t.Context(), v, number)
	if err != nil {
		f.t.Fatal(err)
	}

	return d
}

// TestAnAgentCannotHideABlockerByMovingATask: T-5 is the work of an agent in a
// project, its subtask T-6 is the word of the user, and T-6 blocks a task that
// agents see. Out of its project T-5 stays visible, and T-6 does not.
func TestAnAgentCannotHideABlockerByMovingATask(t *testing.T) {
	f := open(t)
	ctx := t.Context()

	top := f.add(task.NewTask{Title: "top"})
	part, err := f.AddTask(ctx, f.user, task.NewTask{Title: "part", Parent: top.ID, Source: "user"})
	if err != nil {
		t.Fatal(err)
	}

	blocked := f.add(task.NewTask{Title: "blocked"})
	if _, err := f.Block(ctx, f.agent, blocked.Number, part.Number); err != nil {
		t.Fatal(err)
	}

	_, err = f.EditTask(
		ctx,
		f.agent,
		top.Number,
		task.Patch{Project: task.Null[string](), Docket: task.Some("Life")},
	)

	e, ok := errors.AsType[*task.Error](err)
	if !ok {
		t.Fatalf("the move gave %v", err)
	}

	if strings.Contains(e.Message+e.Hint, part.ID) || e.Hint == "" {
		t.Errorf("the error names the hidden task or has no hint: %+v", e)
	}

	if d := f.detailAs(f.agent, top.Number); d.Project != f.top {
		t.Errorf("the task moved to %q", d.Project)
	}

	if d := f.detailAs(f.agent, blocked.Number); len(d.BlockedBy) != 1 {
		t.Errorf("the blockers are %+v", d.BlockedBy)
	}
}

// TestAnAgentSeesNoCountOrParentOfAHiddenTask: in a docket, a task of the
// agent has a subtask of the user, and a task of the agent is a subtask of a
// task of the user.
func TestAnAgentSeesNoCountOrParentOfAHiddenTask(t *testing.T) {
	f := open(t)
	ctx := t.Context()

	mine := f.add(task.NewTask{Title: "mine", Docket: "Life"})

	hidden, err := f.AddTask(
		ctx,
		f.user,
		task.NewTask{Title: "hidden", Parent: mine.ID, Source: "user"},
	)
	if err != nil {
		t.Fatal(err)
	}

	words, err := f.AddTask(
		ctx,
		f.user,
		task.NewTask{Title: "words", Docket: "Life", Source: "user"},
	)
	if err != nil {
		t.Fatal(err)
	}

	under, err := f.AddTask(
		ctx,
		f.user,
		task.NewTask{Title: "under", Parent: words.ID, Source: "agent"},
	)
	if err != nil {
		t.Fatal(err)
	}

	for _, v := range []task.Viewer{f.agent, f.user} {
		d := f.detailAs(v, mine.Number)
		want := 0

		if v.Role == task.Owner {
			want = 1
		}

		if d.OpenSubtasks != want || len(d.Subtasks) != want {
			t.Errorf(
				"%s sees %d open subtasks and %d listed of %s",
				v.Role,
				d.OpenSubtasks,
				len(d.Subtasks),
				mine.ID,
			)
		}

		for _, it := range f.listedTasks(v, task.Filter{}) {
			if it.Number == mine.Number && it.OpenSubtasks != want {
				t.Errorf("%s sees %d in the list", v.Role, it.OpenSubtasks)
			}
		}
	}

	if d := f.detailAs(f.agent, under.Number); d.Parent != "" {
		t.Errorf("the agent sees the parent %s of a hidden task", d.Parent)
	}

	if d := f.detailAs(f.user, under.Number); d.Parent != words.ID {
		t.Errorf("the owner sees the parent %q", d.Parent)
	}

	// The agent still changes what it sees.
	if _, err := f.EditTask(
		ctx,
		f.agent,
		under.Number,
		task.Patch{Title: task.Some("renamed")},
	); err != nil {
		t.Errorf("the edit of a subtask with a hidden parent gives %v", err)
	}

	// Closing the parent with a hidden open subtask does not name it.
	_, err = f.EditTask(ctx, f.agent, mine.Number, task.Patch{Status: task.Some("done")})

	e, ok := errors.AsType[*task.Error](err)
	if !ok || e.Kind != task.Conflict || strings.Contains(e.Message+e.Hint, hidden.ID) ||
		!strings.Contains(e.Message, "cannot see") || !strings.Contains(e.Hint, "user") {
		t.Errorf("the close gives %v", err)
	}

	// The owner sees the subtask in the message.
	_, err = f.EditTask(ctx, f.user, mine.Number, task.Patch{Status: task.Some("done")})
	if e, ok := errors.AsType[*task.Error](
		err,
	); !ok ||
		!strings.Contains(e.Message, "1 open subtasks") {
		t.Errorf("the owner gets %v", err)
	}
}

func (f *fixture) listedTasks(v task.Viewer, filter task.Filter) []task.Task {
	f.t.Helper()

	filter.Open = true

	l, err := f.Tasks(f.t.Context(), v, filter)
	if err != nil {
		f.t.Fatal(err)
	}

	return l.Tasks
}
