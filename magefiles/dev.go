//go:build mage

package main

import (
	"context"
	"os"
	"path/filepath"

	"github.com/dmikalova/project-standards/dev"
	"github.com/dmikalova/project-standards/testdb"
	"github.com/magefile/mage/sh"
)

// Dev runs the site at http://localhost:8080 against a throwaway Postgres
// (Docker) with sample tasks, and reloads it after each change in internal/
// or cmd/. Open /dev/sign-in?as=roles to sign in as a user with the role of
// the site; as=user, other and admin have no role and are refused. Docker
// must run.
func Dev(ctx context.Context) error {
	tdb, err := testdb.Start(ctx, testdb.Options{Schema: "tasks"})
	if err != nil {
		return err
	}

	defer tdb.Stop()

	// The test sign-in is in this build only, never in the production one.
	if err := os.Setenv("GOFLAGS", "-tags=devsignin"); err != nil {
		return err
	}

	return dev.Run(ctx, dev.Options{
		Main: "./cmd/tasks-server",
		Args: []string{
			"-secrets",
			filepath.Join(os.TempDir(), "tasks-dev-none.json"),
			"-dev-sign-in",
		},
		Env:      []string{"TASKS_DATABASE_URL=" + tdb.URL},
		Generate: func() error { return sh.RunV("go", "tool", "templ", "generate", "-path", templDir) },
	})
}
