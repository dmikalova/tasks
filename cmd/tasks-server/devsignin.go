//go:build devsignin

package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"strings"

	"github.com/dmikalova/login/client"
	"github.com/dmikalova/login/client/clienttest"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/dmikalova/tasks/internal/server"
	"github.com/dmikalova/tasks/internal/task"
)

// This file is in the build of `mage dev` and `mage ui:check` only (the tag
// devsignin). The production binary has no flag and no code of the test
// sign-in.
func init() {
	on := flag.Bool(
		"dev-sign-in", false,
		"serve /dev/sign-in, which signs a test person in, and add sample tasks, for local work",
	)

	devSignIn = func(
		ctx context.Context, opts *server.Options, databaseURL string, log *slog.Logger,
	) error {
		if !*on {
			return nil
		}

		// The sample tasks go into the database, so only a local one may
		// have them. Check before anything is written.
		if err := requireLocal(databaseURL); err != nil {
			return err
		}

		s, err := clienttest.New(clienttest.Config{Domain: client.MklvTech})
		if err != nil {
			return err
		}

		log.Warn("/dev/sign-in is on: a test person can sign in")

		opts.Login, opts.DevSignIn = s.Client(), s.Handler()

		return seed(ctx, opts.Store)
	}
}

// seed gives the test person of the roles (as=roles, the one with the role
// tasks-user) sample tasks, if they have none. Run it on a throwaway database.
func seed(ctx context.Context, st server.Store) error {
	who := task.Viewer{Role: task.Owner, Account: clienttest.DevRolesID}

	list, err := st.Tasks(ctx, who, task.Filter{Limit: 1})
	if err != nil {
		return err
	}

	if len(list.Tasks) > 0 {
		return nil
	}

	for _, p := range []task.NewProject{
		{Path: "home", Name: "Home", Visibility: task.Private},
		{Path: "work", Name: "Work", Visibility: task.Agents},
		{Path: "work/site", Name: "Site", Visibility: task.Agents},
	} {
		if _, err := st.AddProject(ctx, who, p); err != nil {
			return err
		}
	}

	for _, t := range []task.NewTask{
		{Project: "home", Title: "Renew the passport", Status: task.StatusReady},
		{Project: "home", Title: "Plan the move", Body: "A **private** note.", Status: task.StatusActive},
		{Project: "work/site", Title: "Fix the sign-in page", Status: task.StatusInReview},
		{Project: "work/site", Title: "Write the release notes", Status: task.StatusWaiting},
		{Project: "work", Title: "Try the new editor", Status: task.StatusIdea},
	} {
		if _, err := st.AddTask(ctx, who, t); err != nil {
			return err
		}
	}

	return nil
}

// requireLocal fails unless every host of the database URL is this machine:
// localhost, 127.0.0.1, ::1 or a unix socket. The error never shows the URL,
// which has the password.
func requireLocal(databaseURL string) error {
	cfg, err := pgconn.ParseConfig(databaseURL)
	if err != nil {
		return errors.New("-dev-sign-in: the database URL is not valid")
	}

	hosts := []string{cfg.Host}
	for _, f := range cfg.Fallbacks {
		hosts = append(hosts, f.Host)
	}

	for _, h := range hosts {
		if h != "localhost" && h != "127.0.0.1" && h != "::1" && !strings.HasPrefix(h, "/") {
			return errors.New("-dev-sign-in adds sample tasks, so it runs only against a " +
				"database on this machine (localhost, 127.0.0.1, ::1 or a unix socket): " +
				"use mage dev or mage ui:check")
		}
	}

	return nil
}
