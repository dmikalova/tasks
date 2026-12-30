package store

import (
	"slices"
	"testing"

	"github.com/dmikalova/tasks/internal/task"
)

func (f *fixture) subtask(of task.Item, title string) task.Item {
	f.t.Helper()

	it, err := f.AddItem(f.t.Context(), task.Agent, task.NewItem{Title: title, Parent: of.ID})
	if err != nil {
		f.t.Fatal(err)
	}

	return it
}

func (f *fixture) detail(number int64) task.Detail {
	f.t.Helper()

	d, err := f.Item(f.t.Context(), task.Agent, number)
	if err != nil {
		f.t.Fatal(err)
	}

	return d
}

// refusedEdit fails unless the store refuses the patch with the kind.
func (f *fixture) refusedEdit(name string, number int64, p task.ItemPatch, k task.Kind) {
	f.t.Helper()
	f.t.Run(name, func(t *testing.T) {
		_, err := f.EditItem(t.Context(), task.Agent, number, p)
		want(t, err, k)
	})
}

func toParent(id string) task.ItemPatch { return task.ItemPatch{Parent: task.Some(id)} }

func toStatus(s string) task.ItemPatch { return task.ItemPatch{Status: task.Some(s)} }

func TestASubtaskFollowsItsParent(t *testing.T) {
	f := open(t)
	one, two := 1, 2

	f.project(task.Agent, f.top+"/other")

	parent := f.item(task.NewItem{Title: "parent", Milestone: &one})
	sub := f.subtask(parent, "added")
	loose := f.item(task.NewItem{Title: "loose"})

	if sub.Parent != parent.ID || sub.Project != f.top || *sub.Milestone != one {
		t.Errorf("the new subtask is %+v", sub)
	}

	moved := f.edit(loose.Number, toParent(parent.ID))
	if moved.Parent != parent.ID || moved.Milestone == nil || *moved.Milestone != one {
		t.Errorf("the item is %+v after it became a subtask", moved)
	}

	f.edit(parent.Number, task.ItemPatch{
		Project: task.Some(f.top + "/other"), Milestone: task.Some(two),
	})

	for _, number := range []int64{sub.Number, loose.Number} {
		if d := f.detail(number); d.Project != f.top+"/other" || *d.Milestone != two {
			t.Errorf("%s is in %s milestone %d", d.ID, d.Project, *d.Milestone)
		}
	}

	f.refusedEdit("own project", sub.Number,
		task.ItemPatch{Project: task.Some(f.top)}, task.Invalid)
	f.refusedEdit("own milestone", sub.Number,
		task.ItemPatch{Milestone: task.Null[int]()}, task.Invalid)

	free := f.edit(sub.Number, task.ItemPatch{
		Parent: task.Null[string](), Project: task.Some(f.top),
	})
	if free.Parent != "" || free.Project != f.top {
		t.Errorf("the item is %+v after it left the parent", free)
	}

	if d := f.detail(parent.Number); d.OpenSubtasks != 1 || len(d.Subtasks) != 1 {
		t.Errorf("the parent has %d subtasks: %v", d.OpenSubtasks, d.Subtasks)
	}
}

func TestAParentClosesLast(t *testing.T) {
	f := open(t)
	parent := f.item(task.NewItem{Title: "parent"})
	first := f.subtask(parent, "first")
	second := f.subtask(parent, "second")

	f.edit(first.Number, toStatus(task.StatusDone))
	f.refusedEdit("open subtask", parent.Number, toStatus(task.StatusDone), task.Conflict)
	f.refusedEdit("open subtask, drop", parent.Number, toStatus(task.StatusDropped), task.Conflict)

	if d := f.detail(parent.Number); d.OpenSubtasks != 1 || d.ClosedSubtasks != 1 ||
		d.Subtasks[0].ID != second.ID {
		t.Errorf("the parent has %+v", d)
	}

	f.edit(second.Number, toStatus(task.StatusDropped))
	f.edit(parent.Number, toStatus(task.StatusDone))

	f.refusedEdit("open again", first.Number, toStatus(task.StatusReady), task.Conflict)

	_, err := f.AddItem(t.Context(), task.Agent, task.NewItem{Title: "late", Parent: parent.ID})
	want(t, err, task.Conflict)

	loose := f.item(task.NewItem{Title: "loose"})
	f.refusedEdit("closed parent", loose.Number, toParent(parent.ID), task.Conflict)
}

func TestSubtasksHaveOneLevel(t *testing.T) {
	f := open(t)
	parent := f.item(task.NewItem{Title: "parent"})
	sub := f.subtask(parent, "sub")
	loose := f.item(task.NewItem{Title: "loose"})

	f.refusedEdit("itself", loose.Number, toParent(loose.ID), task.Invalid)
	f.refusedEdit("below a subtask", loose.Number, toParent(sub.ID), task.Invalid)
	f.refusedEdit("has subtasks", parent.Number, toParent(loose.ID), task.Invalid)
	f.refusedEdit("absent", loose.Number, toParent("T-999999999"), task.NotFound)
}

func TestAParentDoesNotBlockItsSubtask(t *testing.T) {
	f := open(t)
	parent := f.item(task.NewItem{Title: "parent"})
	sub := f.subtask(parent, "sub")
	loose := f.item(task.NewItem{Title: "loose"})

	_, err := f.Block(t.Context(), task.Agent, sub.Number, parent.Number)
	want(t, err, task.Conflict)

	if _, err := f.Block(t.Context(), task.Agent, loose.Number, parent.Number); err != nil {
		t.Fatal(err)
	}

	f.refusedEdit("blocked by the parent", loose.Number, toParent(parent.ID), task.Conflict)
}

func TestSubtasksInTheLists(t *testing.T) {
	f := open(t)
	ready := task.StatusReady
	low := f.item(task.NewItem{Title: "low", Status: ready, Priority: 4})
	f.item(task.NewItem{Title: "high", Status: ready, Priority: 1})
	f.subtask(low, "sub b")

	a := f.subtask(low, "sub a")
	f.edit(a.Number, task.ItemPatch{Priority: task.Some(1)})

	waits := f.subtask(low, "sub waits")
	f.edit(
		waits.Number,
		task.ItemPatch{Status: task.Some(task.StatusWaiting), Priority: task.Some(4)},
	)

	l, err := f.Items(t.Context(), task.Agent, task.Filter{Project: f.top})
	if err != nil {
		t.Fatal(err)
	}

	order := []string{"high", "low", "sub a", "sub b", "sub waits"}
	if got := titles(l.Items); !slices.Equal(got, order) {
		t.Errorf("the list is %q, want %q", got, order)
	}

	n, err := f.Next(t.Context(), task.Agent, f.top, 10)
	if err != nil {
		t.Fatal(err)
	}

	if got := titles(n.Next); !slices.Equal(got, []string{"high", "low"}) {
		t.Errorf("next is %q", got)
	}

	if got := titles(n.Waiting); !slices.Equal(got, []string{"sub waits"}) {
		t.Errorf("waiting is %q", got)
	}
}
