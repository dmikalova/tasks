package store

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/dmikalova/project-standards/testdb"

	"github.com/dmikalova/tasks/internal/task"
)

const databaseEnv = "TASKS_TEST_DATABASE_URL"

func TestMain(m *testing.M) {
	os.Exit(testdb.Main(m, testdb.Options{Schema: "tasks", Root: "../..", Env: databaseEnv}))
}

// fixture is a store with one top project of its own, so the tests can share
// a database.
type fixture struct {
	*Store
	t   *testing.T
	top string
	// agent and owner see the account of this fixture.
	agent, user task.Viewer
}

func open(t *testing.T) *fixture {
	t.Helper()

	url := os.Getenv(databaseEnv)
	if url == "" {
		t.Skip("no test database")
	}

	s, err := Open(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(s.Close)

	acct := "a-" + strings.ToLower(rand.Text())
	f := &fixture{Store: s, t: t, top: "t-" + strings.ToLower(rand.Text()),
		agent: task.Viewer{Role: task.Agent, Account: acct},
		user:  task.Viewer{Role: task.Owner, Account: acct}}
	f.project(f.agent, f.top)

	return f
}

func (f *fixture) project(v task.Viewer, path string) task.Project {
	f.t.Helper()

	p, err := f.AddProject(f.t.Context(), v, task.NewProject{Path: path})
	if err != nil {
		f.t.Fatal(err)
	}

	return p
}

func (f *fixture) item(n task.NewItem) task.Item {
	f.t.Helper()

	if n.Project == "" {
		n.Project = f.top
	}

	if n.Title == "" {
		n.Title = "an item"
	}

	it, err := f.AddItem(f.t.Context(), f.agent, n)
	if err != nil {
		f.t.Fatal(err)
	}

	return it
}

func (f *fixture) edit(number int64, p task.ItemPatch) task.Item {
	f.t.Helper()

	it, err := f.EditItem(f.t.Context(), f.agent, number, p)
	if err != nil {
		f.t.Fatal(err)
	}

	return it
}

// want fails unless err is a task.Error of the kind, and returns it.
func want(t *testing.T, err error, k task.Kind) task.Error {
	t.Helper()

	e, ok := errors.AsType[*task.Error](err)
	if !ok || e.Kind != k {
		t.Fatalf("the error is %v, want the kind %d", err, k)
	}

	if e.Hint == "" {
		t.Errorf("%q has no hint", e.Message)
	}

	return *e
}

func TestVisibilityOfANewProject(t *testing.T) {
	f := open(t)

	private := f.project(f.user, f.top+"-own")
	if private.Visibility != task.Private {
		t.Errorf("a top project of the owner is %s", private.Visibility)
	}

	if below := f.project(f.user, f.top+"-own/below"); below.Visibility != task.Private {
		t.Errorf("a project below a private one is %s", below.Visibility)
	}

	if below := f.project(f.user, f.top+"/below"); below.Visibility != task.Agents {
		t.Errorf("a project below a visible one is %s", below.Visibility)
	}

	_, err := f.AddProject(t.Context(), f.user, task.NewProject{
		Path: f.top + "-own/open", Visibility: task.Agents,
	})
	want(t, err, task.Invalid)

	_, err = f.AddProject(t.Context(), f.agent, task.NewProject{Path: f.top + "-own/sub"})
	want(t, err, task.NotFound)
}

func TestProjectTakesThePriorityAbove(t *testing.T) {
	f := open(t)

	_, err := f.EditProject(
		t.Context(),
		f.agent,
		f.top,
		task.ProjectPatch{Priority: task.Some(1)},
	)
	if err != nil {
		t.Fatal(err)
	}

	if p := f.project(f.agent, f.top+"/below"); p.Priority != 1 {
		t.Errorf("the priority is %d, want 1", p.Priority)
	}
}

func TestMoveProject(t *testing.T) {
	f := open(t)
	f.project(f.agent, f.top+"/a")
	f.project(f.agent, f.top+"/a/b")
	it := f.item(task.NewItem{Project: f.top + "/a/b"})

	move := func(from, to string) error {
		_, err := f.EditProject(
			t.Context(),
			f.agent,
			from,
			task.ProjectPatch{Path: task.Some(to)},
		)

		return err
	}

	want(t, move(f.top+"/a", f.top+"/a/b/a"), task.Invalid)
	want(t, move(f.top+"/a", "no-such-project/a"), task.NotFound)
	want(t, move(f.top+"/a/b", f.top+"/a"), task.Conflict)

	if err := move(f.top+"/a", f.top+"/c"); err != nil {
		t.Fatal(err)
	}

	d, err := f.Item(t.Context(), f.agent, it.Number)
	if err != nil {
		t.Fatal(err)
	}

	if d.Project != f.top+"/c/b" {
		t.Errorf("the item is in %s", d.Project)
	}
}

func TestArchive(t *testing.T) {
	f := open(t)
	f.project(f.agent, f.top+"/old")
	f.item(task.NewItem{Project: f.top + "/old"})

	archive := func(on bool) {
		t.Helper()

		_, err := f.EditProject(t.Context(), f.agent, f.top+"/old",
			task.ProjectPatch{Archived: task.Some(on)})
		if err != nil {
			t.Fatal(err)
		}
	}

	open := func(project string) int {
		t.Helper()

		l, err := f.Items(t.Context(), f.agent, task.Filter{Project: project})
		if err != nil {
			t.Fatal(err)
		}

		return l.Total
	}

	archive(true)

	if n := open(f.top); n != 0 {
		t.Errorf("the project above shows %d archived items", n)
	}

	if n := open(f.top + "/old"); n != 1 {
		t.Errorf("the archived project itself shows %d items, want 1", n)
	}

	_, err := f.AddItem(t.Context(), f.agent, task.NewItem{Project: f.top + "/old", Title: "x"})
	want(t, err, task.Conflict)

	archive(false)

	if n := open(f.top); n != 1 {
		t.Errorf("the restored project shows %d items, want 1", n)
	}
}

func TestStatusTimes(t *testing.T) {
	f := open(t)
	it := f.item(task.NewItem{})

	if it.StartedAt != nil || it.ClosedAt != nil || it.Status != task.StatusIdea {
		t.Fatalf("a new item is %+v", it)
	}

	set := func(s string) task.Item {
		t.Helper()

		return f.edit(it.Number, task.ItemPatch{Status: task.Some(s)})
	}

	started := set(task.StatusActive).StartedAt
	if started == nil {
		t.Fatal("an active item has no start")
	}

	set(task.StatusWaiting)

	if again := set(task.StatusActive).StartedAt; again == nil || !again.Equal(*started) {
		t.Errorf("the start changed from %v to %v", started, again)
	}

	done := set(task.StatusDone)
	if done.ClosedAt == nil {
		t.Fatal("a done item has no close time")
	}

	if d := set(task.StatusDropped); d.ClosedAt == nil || !d.ClosedAt.Equal(*done.ClosedAt) {
		t.Errorf("the close time changed from %v to %v", done.ClosedAt, d.ClosedAt)
	}

	if set(task.StatusReady).ClosedAt != nil {
		t.Error("an open item has a close time")
	}
}

func TestPatchKeepsTheOtherFields(t *testing.T) {
	f := open(t)
	two := 2
	it := f.item(task.NewItem{Title: "first", Body: "text", Milestone: &two, Priority: 1})

	got := f.edit(it.Number, task.ItemPatch{Title: task.Some("second")})
	if got.Title != "second" || got.Body != "text" || *got.Milestone != 2 || got.Priority != 1 {
		t.Errorf("the item is %+v", got)
	}

	if got := f.edit(it.Number, task.ItemPatch{Milestone: task.Null[int]()}); got.Milestone != nil {
		t.Errorf("the milestone is %d, want none", *got.Milestone)
	}
}

func TestOneThreadClaims(t *testing.T) {
	f := open(t)
	it := f.item(task.NewItem{Status: task.StatusReady})

	var (
		wg   sync.WaitGroup
		errs = make([]error, 8)
	)

	for i := range errs {
		wg.Go(func() {
			_, errs[i] = f.EditItem(t.Context(), f.agent, it.Number, task.ItemPatch{
				Status: task.Some(task.StatusActive), IfStatus: task.Some(task.StatusReady),
			})
		})
	}

	wg.Wait()

	won := 0

	for _, err := range errs {
		if err == nil {
			won++

			continue
		}

		if e := want(t, err, task.Conflict); e.Status != task.StatusActive {
			t.Errorf("the conflict has the status %q", e.Status)
		}
	}

	if won != 1 {
		t.Errorf("%d threads have the item, want 1", won)
	}
}

func TestNextOrder(t *testing.T) {
	f := open(t)
	ctx := t.Context()
	one, two := 1, 2

	for path, p := range map[string]int{"/high": 1, "/low": 4} {
		_, err := f.AddProject(ctx, f.agent, task.NewProject{Path: f.top + path, Priority: p})
		if err != nil {
			t.Fatal(err)
		}
	}

	add := func(title, project string, m *int, priority int) task.Item {
		return f.item(task.NewItem{
			Title: title, Project: f.top + project, Milestone: m, Priority: priority,
			Status: task.StatusReady,
		})
	}

	add("8 low project", "/low", &one, 1)
	add("7 backlog", "/high", nil, 1)
	add("5 milestone 2", "/high", &two, 1)
	add("3 milestone 1, first number", "/high", &one, 3)
	add("4 milestone 1, second number", "/high", &one, 3)
	add("2 milestone 1, priority 2", "/high", &one, 2)

	blocker := add("1 the blocker", "/high", &one, 1)
	blocked := add("1b blocked", "/high", &one, 1)
	add("6 milestone 2, idea", "/high", &two, 2)

	if _, err := f.Block(ctx, f.agent, blocked.Number, blocker.Number); err != nil {
		t.Fatal(err)
	}

	waiting := add("waits", "/low", nil, 4)
	f.edit(waiting.Number, task.ItemPatch{Status: task.Some(task.StatusWaiting)})

	active := add("in work", "/low", nil, 4)
	f.edit(active.Number, task.ItemPatch{Status: task.Some(task.StatusActive)})

	review := add("in review", "/low", nil, 4)
	f.edit(review.Number, task.ItemPatch{Status: task.Some(task.StatusInReview)})

	next := func(limit int) task.Next {
		t.Helper()

		n, err := f.Next(ctx, f.agent, f.top, limit)
		if err != nil {
			t.Fatal(err)
		}

		return n
	}

	n := next(100)

	got := titles(n.Next)
	if len(got) != 8 || !slices.IsSorted(got) || slices.Contains(got, "1b blocked") {
		t.Errorf("the order is %q", got)
	}

	if w := titles(n.Waiting); !slices.Equal(w, []string{"waits"}) {
		t.Errorf("waiting is %q", w)
	}

	if a := titles(n.Active); !slices.Equal(a, []string{"in work", "in review"}) {
		t.Errorf("active is %q", a)
	}

	if got := next(2).Next; len(got) != 2 {
		t.Errorf("the limit of 2 gives %d items", len(got))
	}

	f.edit(blocker.Number, task.ItemPatch{Status: task.Some(task.StatusDone)})

	if got := titles(next(1).Next); got[0] != "1b blocked" {
		t.Errorf("after the blocker is done, the first item is %q", got[0])
	}
}

func titles(items []task.Item) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.Title)
	}

	return out
}

func TestBlockers(t *testing.T) {
	f := open(t)
	ctx := t.Context()
	a, b, c := f.item(task.NewItem{}), f.item(task.NewItem{}), f.item(task.NewItem{})

	block := func(item, by task.Item) error {
		_, err := f.Block(ctx, f.agent, item.Number, by.Number)

		return err
	}

	want(t, block(a, a), task.Invalid)

	for range 2 {
		if err := errors.Join(block(a, b), block(b, c)); err != nil {
			t.Fatal(err)
		}
	}

	want(t, block(b, a), task.Conflict)
	want(t, block(c, a), task.Conflict)
	want(t, block(c, task.Item{Number: 1 << 40}), task.NotFound)

	d, err := f.Item(ctx, f.agent, b.Number)
	if err != nil {
		t.Fatal(err)
	}

	if len(d.BlockedBy) != 1 || d.BlockedBy[0].ID != c.ID || len(d.Blocks) != 1 ||
		d.Blocks[0].ID != a.ID {
		t.Errorf("%s is blocked by %v and blocks %v", b.ID, d.BlockedBy, d.Blocks)
	}

	if _, err := f.Unblock(ctx, f.agent, b.Number, c.Number); err != nil {
		t.Fatal(err)
	}

	if err := block(c, a); err != nil {
		t.Errorf("after the unblock there is no cycle: %v", err)
	}
}

func TestConcurrentBlocksMakeNoCycle(t *testing.T) {
	f := open(t)
	a, b := f.item(task.NewItem{}), f.item(task.NewItem{})

	var (
		wg   sync.WaitGroup
		errs [2]error
	)

	wg.Go(func() { _, errs[0] = f.Block(t.Context(), f.agent, a.Number, b.Number) })
	wg.Go(func() { _, errs[1] = f.Block(t.Context(), f.agent, b.Number, a.Number) })
	wg.Wait()

	if (errs[0] == nil) == (errs[1] == nil) {
		t.Errorf("the errors are %v, want exactly one", errs)
	}
}

func TestMilestonesRollUp(t *testing.T) {
	f := open(t)
	ctx := t.Context()
	one, two := 1, 2

	f.project(f.agent, f.top+"/a")
	f.project(f.agent, f.top+"/b")
	f.item(task.NewItem{Milestone: &one})
	f.item(task.NewItem{Milestone: &one, Project: f.top + "/a"})
	f.item(task.NewItem{Milestone: &one, Project: f.top + "/a", Status: task.StatusDone})
	f.item(task.NewItem{Milestone: &one, Project: f.top + "/a", Status: task.StatusDropped})
	f.item(task.NewItem{Milestone: &two, Project: f.top + "/b"})
	f.item(task.NewItem{Project: f.top + "/b"})

	name := func(p task.MilestoneText) task.Milestone {
		t.Helper()

		m, err := f.NameMilestone(ctx, f.agent, p)
		if err != nil {
			t.Fatal(err)
		}

		return m
	}

	name(task.MilestoneText{Project: f.top, Number: 1, Title: task.Some("First")})

	m := name(task.MilestoneText{Project: f.top, Number: 1, Description: task.Some("More")})
	if m.Title != "First" || m.Description != "More" || m.Open != 2 || m.Done != 1 {
		t.Errorf("milestone 1 is %+v", m)
	}

	ms, err := f.Milestones(ctx, f.agent, f.top)
	if err != nil {
		t.Fatal(err)
	}

	if len(ms) != 2 || ms[1].Number != 2 || ms[1].Open != 1 || len(ms[0].Parts) != 2 {
		t.Errorf("the milestones are %+v", ms)
	}
}

func TestList(t *testing.T) {
	f := open(t)
	one := 1
	f.item(task.NewItem{Title: "50% faster", Milestone: &one})
	f.item(task.NewItem{Title: "500 faster", Body: "with Snake_case", Status: task.StatusReady})
	f.item(task.NewItem{Title: "closed", Status: task.StatusDone})

	for name, tc := range map[string]struct {
		filter task.Filter
		want   []string
	}{
		"all":              {task.Filter{}, []string{"50% faster", "500 faster", "closed"}},
		"open":             {task.Filter{Open: true}, []string{"50% faster", "500 faster"}},
		"milestone":        {task.Filter{Milestone: &one}, []string{"50% faster"}},
		"backlog":          {task.Filter{Backlog: true, Open: true}, []string{"500 faster"}},
		"status":           {task.Filter{Statuses: []string{"ready", "done"}}, []string{"500 faster", "closed"}},
		"percent is text":  {task.Filter{Text: "50%"}, []string{"50% faster"}},
		"underline, body":  {task.Filter{Text: "snake_C"}, []string{"500 faster"}},
		"quote is text":    {task.Filter{Text: `'); --\`}, []string{}},
		"limit and offset": {task.Filter{Limit: 1, Offset: 1}, []string{"500 faster"}},
	} {
		t.Run(name, func(t *testing.T) {
			tc.filter.Project = f.top

			l, err := f.Items(t.Context(), f.agent, tc.filter)
			if err != nil {
				t.Fatal(err)
			}

			if got := titles(l.Items); !slices.Equal(got, tc.want) {
				t.Errorf("the list is %q, want %q", got, tc.want)
			}
		})
	}

	_, err := f.Items(t.Context(), f.agent, task.Filter{Statuses: []string{"open"}})
	want(t, err, task.Invalid)
}

func TestNotesRefsAndCosts(t *testing.T) {
	f := open(t)
	ctx := t.Context()
	it := f.item(task.NewItem{})

	text := `quotes ' " \ and $1, and a line` + "\n<b>break</b>"
	if _, err := f.AddNote(ctx, f.user, it.Number, task.NewNote{Body: text}); err != nil {
		t.Fatal(err)
	}

	ref := task.NewRef{Kind: "commit", Repo: "den", Ref: "abc"}
	for i, url := range []string{"", "https://example.com/abc", ""} {
		ref.URL = url

		got, added, err := f.AddRef(ctx, f.agent, it.Number, ref)
		if err != nil {
			t.Fatal(err)
		}

		if added != (i == 0) || (i == 2) != (got.URL != "" && url == "") {
			t.Errorf("ref %d is %+v, added %v", i, got, added)
		}
	}

	cost := func(thread, model string, usd float64) {
		t.Helper()

		_, err := f.PutCost(ctx, f.agent, it.Number, task.Cost{
			Thread: thread, Provider: "anthropic", Model: model,
			Input: 100, Output: 10, Cached: 50, USD: usd,
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	cost("one", "opus", 9)
	cost("one", "opus", 0.1)
	cost("two", "opus", 0.2)
	cost("one", "haiku", 0.01)

	d, err := f.Item(ctx, f.agent, it.Number)
	if err != nil {
		t.Fatal(err)
	}

	if len(d.Notes) != 1 || d.Notes[0].Body != text || d.Notes[0].Author != "user" {
		t.Errorf("the notes are %+v", d.Notes)
	}

	if len(d.Refs) != 1 || d.Refs[0].URL != "https://example.com/abc" {
		t.Errorf("the refs are %+v", d.Refs)
	}

	if len(d.Costs.Models) != 2 || d.Costs.USD != 0.31 {
		t.Fatalf("the costs are %+v", d.Costs)
	}

	if m := d.Costs.Models[0]; m.Model != "opus" || m.Threads != 2 || m.Input != 200 ||
		m.USD != 0.3 {
		t.Errorf("the cost of opus is %+v", m)
	}

	_, err = f.PutCost(ctx, f.agent, it.Number, task.Cost{Thread: "x"})
	want(t, err, task.Invalid)
}

func TestOpenHidesTheURL(t *testing.T) {
	_, err := Open(context.Background(), "postgres://u:hunter2@[bad")
	if err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("the error is %v", err)
	}
}

// owner changes a project as the owner.
func (f *fixture) owner(path string, p task.ProjectPatch) (task.Project, error) {
	return f.EditProject(f.t.Context(), f.user, path, p)
}

func TestAMoveOutOfAPrivateProjectStaysPrivate(t *testing.T) {
	f := open(t)
	home := f.top + "-home"

	f.project(f.user, home)
	f.project(f.user, home+"/a")
	f.project(f.user, home+"/a/b")

	// Visible values below a private project come from the time before it was
	// private.
	for _, p := range []string{home, home + "/a", home + "/a/b"} {
		if _, err := f.owner(p, task.ProjectPatch{Visibility: task.Some(task.Agents)}); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := f.owner(home, task.ProjectPatch{Visibility: task.Some(task.Private)}); err != nil {
		t.Fatal(err)
	}

	p, err := f.owner(home+"/a", task.ProjectPatch{Path: task.Some(f.top + "/a")})
	if err != nil || p.Visibility != task.Private {
		t.Fatalf("the moved project is %+v, %v", p, err)
	}

	for _, path := range []string{f.top + "/a", f.top + "/a/b"} {
		_, err := f.Next(t.Context(), f.agent, path, 1)
		want(t, err, task.NotFound)
	}

	// The owner can show it in the same change.
	p, err = f.owner(f.top+"/a", task.ProjectPatch{
		Path: task.Some(f.top + "/c"), Visibility: task.Some(task.Agents),
	})
	if err != nil || p.Visibility != task.Agents {
		t.Errorf("the shown project is %+v, %v", p, err)
	}
}

func TestAnOpenBlockerStaysVisible(t *testing.T) {
	f := open(t)
	ctx := t.Context()
	home := f.top + "-home"

	f.project(f.user, home)
	f.project(f.agent, f.top+"/a")
	f.project(f.agent, f.top+"/a/b")

	item := f.item(task.NewItem{})
	by := f.item(task.NewItem{Project: f.top + "/a/b"})

	if _, err := f.Block(ctx, f.agent, item.Number, by.Number); err != nil {
		t.Fatal(err)
	}

	edit := func(p task.ItemPatch) error {
		_, err := f.EditItem(ctx, f.user, by.Number, p)

		return err
	}
	project := func(p task.ProjectPatch) error {
		_, err := f.owner(f.top+"/a", p)

		return err
	}

	hide := map[string]func() error{
		"move the item":    func() error { return edit(task.ItemPatch{Project: task.Some(home)}) },
		"move the project": func() error { return project(task.ProjectPatch{Path: task.Some(home + "/a")}) },
		"hide the project": func() error {
			return project(task.ProjectPatch{Visibility: task.Some(task.Private)})
		},
	}

	for name, f := range hide {
		e := want(t, f(), task.Conflict)
		if !strings.Contains(e.Hint, "tasks unblock "+item.ID+" --by "+by.ID) {
			t.Errorf("%s: the hint is %q", name, e.Hint)
		}
	}

	d, err := f.Item(ctx, f.agent, item.Number)
	if err != nil || len(d.OpenBlockers) != 1 || d.BlockedBy[0].Project != f.top+"/a/b" {
		t.Fatalf("a refused change left %+v, %v", d, err)
	}

	// A closed blocker does not block, so it can become private. Then it
	// cannot open again.
	if err := edit(task.ItemPatch{Status: task.Some(task.StatusDone)}); err != nil {
		t.Fatal(err)
	}

	if err := hide["hide the project"](); err != nil {
		t.Fatal(err)
	}

	want(t, edit(task.ItemPatch{Status: task.Some(task.StatusReady)}), task.Conflict)

	if _, err := f.Unblock(ctx, f.user, item.Number, by.Number); err != nil {
		t.Fatal(err)
	}

	if err := edit(task.ItemPatch{Status: task.Some(task.StatusReady)}); err != nil {
		t.Error(err)
	}
}

func TestRestoreBelowAnArchivedProject(t *testing.T) {
	f := open(t)
	below := f.top + "/a/b"

	f.project(f.agent, f.top+"/a")
	f.project(f.agent, below)

	set := func(path string, on bool) error {
		_, err := f.EditProject(
			t.Context(),
			f.agent,
			path,
			task.ProjectPatch{Archived: task.Some(on)},
		)

		return err
	}

	if err := errors.Join(set(below, true), set(f.top+"/a", true)); err != nil {
		t.Fatal(err)
	}

	restore := "tasks project edit " + f.top + "/a --archived=false"
	if e := want(t, set(below, false), task.Conflict); !strings.Contains(e.Hint, restore) {
		t.Errorf("the hint of the restore is %q", e.Hint)
	}

	_, err := f.AddItem(t.Context(), f.agent, task.NewItem{Project: below, Title: "x"})
	if e := want(t, err, task.Conflict); !strings.Contains(e.Hint, restore) {
		t.Errorf("the hint of the new item is %q", e.Hint)
	}

	if err := errors.Join(set(f.top+"/a", false), set(below, false)); err != nil {
		t.Error(err)
	}
}
