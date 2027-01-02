package store

import (
	"testing"

	"github.com/dmikalova/tasks/internal/task"
)

// TestAProjectWithoutADocketIsFixedAtEachStart: the old revision can add a
// project during a deploy. The next start gives it a docket, and a task in
// it does not fail.
func TestAProjectWithoutADocketIsFixedAtEachStart(t *testing.T) {
	f := open(t)
	ctx := t.Context()

	if err := f.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	if _, err := f.pool.Exec(ctx, `UPDATE tasks.projects SET docket_id = NULL WHERE owner = $1`,
		f.user.Account); err != nil {
		t.Fatal(err)
	}

	// Before the next start, a task in the project and a change of it work.
	it := f.add(task.NewTask{Project: f.top})
	if _, err := f.EditTask(
		ctx,
		f.user,
		it.Number,
		task.Patch{Title: task.Some("changed")},
	); err != nil {
		t.Fatalf("a project without a docket gives: %v", err)
	}

	if err := f.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	var n int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM tasks.projects
		WHERE owner = $1 AND docket_id IS NULL`, f.user.Account).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d projects have no docket, %v", n, err)
	}
}
