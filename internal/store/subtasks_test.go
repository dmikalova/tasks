package store

import (
	"testing"

	"github.com/dmikalova/tasks/internal/task"
)

func (f *fixture) subtask(of task.Task, title string) task.Task {
	f.t.Helper()

	it, err := f.AddTask(f.t.Context(), f.agent, task.NewTask{Title: title, Parent: of.ID})
	if err != nil {
		f.t.Fatal(err)
	}

	return it
}

func (f *fixture) detail(number int64) task.Detail {
	f.t.Helper()

	d, err := f.Task(f.t.Context(), f.agent, number)
	if err != nil {
		f.t.Fatal(err)
	}

	return d
}

// refusedEdit fails unless the store refuses the patch with the kind.
func (f *fixture) refusedEdit(name string, number int64, p task.Patch, k task.Kind) {
	f.t.Helper()
	f.t.Run(name, func(t *testing.T) {
		_, err := f.EditTask(t.Context(), f.agent, number, p)
		want(t, err, k)
	})
}

func toParent(id string) task.Patch { return task.Patch{Parent: task.Some(id)} }

func toStatus(s string) task.Patch { return task.Patch{Status: task.Some(s)} }

func TestASubtaskFollowsItsTopTask(t *testing.T) {
	f := open(t)

	f.project(f.agent, f.top+"/other")

	parent := f.add(task.NewTask{Title: "parent"})
	sub := f.subtask(parent, "added")
	deep := f.subtask(sub, "deeper")
	loose := f.add(task.NewTask{Title: "loose"})

	if sub.Parent != parent.ID || sub.Project != f.top || deep.Parent != sub.ID ||
		deep.Project != f.top {
		t.Errorf("the new subtasks are %+v and %+v", sub, deep)
	}

	moved := f.edit(loose.Number, toParent(parent.ID))
	if moved.Parent != parent.ID {
		t.Errorf("the task is %+v after it became a subtask", moved)
	}

	f.edit(parent.Number, task.Patch{Project: task.Some(f.top + "/other")})

	for _, number := range []int64{sub.Number, deep.Number, loose.Number} {
		if d := f.detail(number); d.Project != f.top+"/other" {
			t.Errorf("%s is in %s", d.ID, d.Project)
		}
	}

	f.refusedEdit("own project", sub.Number,
		task.Patch{Project: task.Some(f.top)}, task.Invalid)
	f.refusedEdit("own docket", sub.Number,
		task.Patch{Docket: task.Some("Life")}, task.Invalid)

	free := f.edit(sub.Number, task.Patch{
		Parent: task.Null[string](), Project: task.Some(f.top),
	})
	if free.Parent != "" || free.Project != f.top {
		t.Errorf("the task is %+v after it left the parent", free)
	}

	if d := f.detail(deep.Number); d.Project != f.top || d.Parent != sub.ID {
		t.Errorf("the task below moved with its parent: %+v", d)
	}

	if d := f.detail(parent.Number); d.OpenSubtasks != 1 || len(d.Subtasks) != 1 {
		t.Errorf("the parent has %d subtasks: %v", d.OpenSubtasks, d.Subtasks)
	}
}

func TestAParentClosesLast(t *testing.T) {
	f := open(t)
	parent := f.add(task.NewTask{Title: "parent"})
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

	_, err := f.AddTask(t.Context(), f.agent, task.NewTask{Title: "late", Parent: parent.ID})
	want(t, err, task.Conflict)

	loose := f.add(task.NewTask{Title: "loose"})
	f.refusedEdit("closed parent", loose.Number, toParent(parent.ID), task.Conflict)
}

func TestSubtasksHaveAnyDepth(t *testing.T) {
	f := open(t)
	top := f.add(task.NewTask{Title: "top"})
	one := f.subtask(top, "one")
	two := f.subtask(one, "two")
	three := f.subtask(two, "three")
	loose := f.add(task.NewTask{Title: "loose"})

	if d := f.detail(three.Number); d.Parent != two.ID || d.Project != f.top {
		t.Errorf("the third level is %+v", d)
	}

	// A task cannot go below itself or below a task that is below it.
	f.refusedEdit("itself", loose.Number, toParent(loose.ID), task.Invalid)
	f.refusedEdit("cycle of 2", top.Number, toParent(one.ID), task.Invalid)
	f.refusedEdit("cycle of 4", top.Number, toParent(three.ID), task.Invalid)
	f.refusedEdit("absent", loose.Number, toParent("T-999999999"), task.NotFound)

	// A parent closes after its direct subtasks. Each level waits for the one
	// below.
	f.refusedEdit("top with open subtask", top.Number, toStatus(task.StatusDone), task.Conflict)
	f.refusedEdit("middle with open subtask", one.Number, toStatus(task.StatusDone), task.Conflict)
	f.refusedEdit("second level", two.Number, toStatus(task.StatusDone), task.Conflict)

	for _, it := range []task.Task{three, two, one, top} {
		f.edit(it.Number, toStatus(task.StatusDone))
	}

	// A task that moves takes its subtasks along.
	moved := f.add(task.NewTask{Title: "moved"})
	f.edit(loose.Number, toParent(moved.ID))
	f.edit(moved.Number, task.Patch{Docket: task.Some("Life"), Project: task.Null[string]()})

	for _, n := range []int64{moved.Number, loose.Number} {
		if d := f.detail(n); d.Docket != "Life" || d.Project != "" {
			t.Errorf("%s is in %q, project %q", d.ID, d.Docket, d.Project)
		}
	}
}

func TestAParentDoesNotBlockItsSubtask(t *testing.T) {
	f := open(t)
	parent := f.add(task.NewTask{Title: "parent"})
	sub := f.subtask(parent, "sub")
	deep := f.subtask(sub, "deep")
	loose := f.add(task.NewTask{Title: "loose"})

	_, err := f.Block(t.Context(), f.agent, sub.Number, parent.Number)
	want(t, err, task.Conflict)

	// No task above blocks a task below, at any depth.
	_, err = f.Block(t.Context(), f.agent, deep.Number, parent.Number)
	want(t, err, task.Conflict)

	if _, err := f.Block(t.Context(), f.agent, loose.Number, parent.Number); err != nil {
		t.Fatal(err)
	}

	f.refusedEdit("blocked by the parent", loose.Number, toParent(parent.ID), task.Conflict)
}
