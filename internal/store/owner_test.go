package store

import (
	"context"
	"slices"
	"testing"

	"github.com/dmikalova/tasks/internal/task"
)

// second is another account of the same database.
func (f *fixture) second() (task.Viewer, task.Viewer) {
	acct := f.user.Account + "-2"

	return task.Viewer{
		Role:    task.Agent,
		Account: acct,
	}, task.Viewer{
		Role:    task.Owner,
		Account: acct,
	}
}

func TestASecondAccountSeesNothing(t *testing.T) {
	f := open(t)
	n := f.item(task.NewItem{Project: f.top, Title: "mine", Source: task.SourceAgent})
	_, user2 := f.second()
	ctx := t.Context()

	if ps, err := f.Projects(ctx, user2, true); err != nil || len(ps) != 0 {
		t.Errorf("the second account sees projects %v, %v", ps, err)
	}

	if l, err := f.Items(ctx, user2, task.Filter{Limit: 100}); err != nil || l.Total != 0 {
		t.Errorf("the second account sees items %+v, %v", l, err)
	}

	if _, err := f.Item(ctx, user2, n.Number); err == nil {
		t.Error("the second account reads an item of the first")
	}

	if _, err := f.AddNote(ctx, user2, n.Number, task.NewNote{Body: "x"}); err == nil {
		t.Error("the second account writes a note on an item of the first")
	}

	if _, err := f.EditItem(ctx, user2, n.Number, task.ItemPatch{}); err == nil {
		t.Error("the second account edits an item of the first")
	}

	// The same path is free for the second account.
	if _, err := f.AddProject(ctx, user2, task.NewProject{Path: f.top}); err != nil {
		t.Errorf("the path is taken across accounts: %v", err)
	}
}

func TestClaimExportAndDelete(t *testing.T) {
	f := open(t)
	f.item(task.NewItem{Project: f.top, Title: "mine", Source: task.SourceAgent})
	ctx := t.Context()

	ex, err := f.Export(ctx, f.user.Account)
	if err != nil || len(ex["projects"]) != 1 || len(ex["items"]) != 1 {
		t.Fatalf("the export is %v, %v", ex, err)
	}

	if err := f.DeleteAccount(ctx, f.user.Account); err != nil {
		t.Fatal(err)
	}

	if ex, _ := f.Export(ctx, f.user.Account); len(ex["projects"])+len(ex["items"]) != 0 {
		t.Errorf("the delete leaves %v", ex)
	}

	if err := f.DeleteAccount(ctx, f.user.Account); err != nil {
		t.Errorf("a second delete fails: %v", err)
	}

	if err := f.DeleteAccount(ctx, ""); err == nil {
		t.Error("an empty account deletes")
	}
}

func TestClaimGivesOnlyRowsWithoutAnOwner(t *testing.T) {
	f := open(t)
	f.item(task.NewItem{Project: f.top, Title: "mine", Source: task.SourceAgent})

	slug := f.top + "-old"
	if _, err := f.pool.Exec(t.Context(),
		`INSERT INTO tasks.projects (slug, name) VALUES ($1, 'old')`, slug); err != nil {
		t.Fatal(err)
	}

	_, user2 := f.second()

	p, _, err := f.Claim(t.Context(), user2.Account)
	if err != nil || p < 1 {
		t.Fatalf("the claim is %d, %v", p, err)
	}

	ps, _ := f.Projects(t.Context(), user2, true)
	if !slices.ContainsFunc(ps, func(p task.Project) bool { return p.Path == slug }) {
		t.Errorf("the claimer does not have the project without an owner: %v", ps)
	}

	for _, v := range []task.Viewer{f.user} {
		ps, _ := f.Projects(t.Context(), v, true)
		for _, p := range ps {
			if p.Path == slug {
				t.Error("a claim took a row that had an owner, or the row went to both")
			}
		}
	}

	if p, i, err := f.Claim(t.Context(), f.user.Account); err != nil || p+i != 0 {
		t.Errorf("a second claim takes %d and %d rows, %v", p, i, err)
	}
}

func TestClaimRefusesASlugOfTheClaimer(t *testing.T) {
	f := open(t)

	if _, err := f.pool.Exec(t.Context(),
		`INSERT INTO tasks.projects (slug, name) VALUES ($1, 'old')`, f.top); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = f.pool.Exec(
			context.Background(),
			`DELETE FROM tasks.projects WHERE owner IS NULL AND slug = $1`,
			f.top,
		)
	})

	if _, _, err := f.Claim(t.Context(), f.user.Account); err == nil {
		t.Error("the claim runs into a unique index")
	}
}
