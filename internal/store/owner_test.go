package store

import (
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
