//go:build devsignin

package main

import (
	"context"
	"flag"
	"log/slog"
	"strings"
	"testing"

	"github.com/dmikalova/tasks/internal/server"
	"github.com/dmikalova/tasks/internal/task"
)

// seedStore is a store that holds the tasks that the seed adds.
type seedStore struct {
	server.Store
	tasks []task.NewTask
}

func (s *seedStore) Tasks(context.Context, task.Viewer, task.Filter) (task.List, error) {
	return task.List{Tasks: make([]task.Task, len(s.tasks))}, nil
}

func (s *seedStore) AddProject(
	context.Context, task.Viewer, task.NewProject,
) (task.Project, error) {
	return task.Project{}, nil
}

func (s *seedStore) AddTask(_ context.Context, _ task.Viewer, t task.NewTask) (task.Task, error) {
	s.tasks = append(s.tasks, t)

	return task.Task{}, nil
}

// TestDevSignInFlag: the flag turns on the handler and the sample tasks, and
// without it the hook does nothing.
func TestDevSignInFlag(t *testing.T) {
	if flag.Lookup("dev-sign-in") == nil {
		t.Fatal("the build with the tag devsignin has no flag -dev-sign-in")
	}

	st := &seedStore{}
	opts := server.Options{Store: st}

	if err := devSignIn(t.Context(), &opts, local, slog.Default()); err != nil {
		t.Fatal(err)
	}

	if opts.DevSignIn != nil || opts.Login != nil || len(st.tasks) > 0 {
		t.Fatal("the hook did something without the flag")
	}

	if err := flag.Set("dev-sign-in", "true"); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = flag.Set("dev-sign-in", "false") })

	if err := devSignIn(t.Context(), &opts, local, slog.Default()); err != nil {
		t.Fatal(err)
	}

	if opts.DevSignIn == nil || opts.Login == nil {
		t.Error("the flag did not turn on the test sign-in")
	}

	if len(st.tasks) == 0 {
		t.Error("the flag added no sample tasks")
	}

	// A store that has tasks is left alone.
	n := len(st.tasks)
	if err := seed(t.Context(), st); err != nil || len(st.tasks) != n {
		t.Errorf("seeded a store that has tasks: %v, %d tasks", err, len(st.tasks))
	}
}

const local = "postgres://postgres:pw@127.0.0.1:55432/app?sslmode=disable"

// TestDevSignInOnlyLocalDatabase: a database that is not on this machine makes
// the hook fail before it writes anything.
func TestDevSignInOnlyLocalDatabase(t *testing.T) {
	if err := flag.Set("dev-sign-in", "true"); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = flag.Set("dev-sign-in", "false") })

	for url, ok := range map[string]bool{
		local:                            true,
		"postgres://u:pw@localhost/app":  true,
		"postgres://u:pw@[::1]:5432/app": true,
		"postgres://u:pw@/app?host=/var/run/postgresql":         true,
		"postgres://u:pw@db.example.supabase.com:6543/postgres": false,
		"postgres://u:pw@10.0.0.5/app":                          false,
		"postgres://u:pw@localhost.evil.example/app":            false,
		"postgres://u:pw@localhost,db.example.com/app":          false,
		"host=db.example.com user=u password=pw dbname=app":     false,
		"not a url \x00": false,
		"postgres://u:pw@127.0.0.1/app?host=db.example.com": false,
	} {
		st := &seedStore{}
		opts := server.Options{Store: st}
		err := devSignIn(t.Context(), &opts, url, slog.Default())

		if (err == nil) != ok {
			t.Errorf("%q: error = %v, want ok = %v", url, err, ok)
		}

		if err != nil &&
			(len(st.tasks) > 0 || opts.DevSignIn != nil || strings.Contains(err.Error(), "pw")) {
			t.Errorf("%q: refused, but wrote %d tasks, set the handler, or leaked: %v",
				url, len(st.tasks), err)
		}
	}
}
