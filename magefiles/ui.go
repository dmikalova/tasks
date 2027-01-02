//go:build mage

package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"time"

	"github.com/dmikalova/project-standards/testdb"
	"github.com/magefile/mage/mg"
	"github.com/magefile/mage/sh"
)

// UI holds the browser checks of the pages.
type UI mg.Namespace

// Check builds the site with the test sign-in (the tag devsignin), starts it
// on a free port against a throwaway Postgres with sample tasks, and runs the
// uicheck module in headless Chrome, signed in as a user with the role: the
// overview and a task page, at a desk width and a phone width. The
// screenshots go to tmp/ui. It needs Chrome (chromium) and Docker, so it is
// not part of ci:check.
func (UI) Check() error {
	tdb, err := testdb.Start(context.Background(), testdb.Options{Schema: "tasks"})
	if err != nil {
		return err
	}

	defer tdb.Stop()

	bin := "tmp/ui/tasks-server"
	// The tag devsignin adds the test sign-in. The production build has none.
	if err := sh.RunV(
		"go", "build", "-tags", "devsignin", "-o", bin, "./cmd/tasks-server",
	); err != nil {
		return err
	}

	port, err := freePort()
	if err != nil {
		return err
	}

	srv := exec.Command(bin, "-secrets", "tmp/ui/none.json", "-dev-sign-in")
	srv.Env = append(
		os.Environ(),
		"PORT="+strconv.Itoa(port),
		"TASKS_DATABASE_URL="+tdb.URL,
	)
	srv.Stderr = os.Stderr

	if err := srv.Start(); err != nil {
		return err
	}

	defer func() { _ = srv.Process.Kill() }()

	base := "http://localhost:" + strconv.Itoa(port)
	if err := waitUp(base + "/health"); err != nil {
		return err
	}

	out, err := os.Getwd()
	if err != nil {
		return err
	}

	return sh.RunV("go", "-C", "uicheck", "run", ".", "-base", base, "-out", out+"/tmp/ui")
}

// freePort returns a TCP port that no program listens on.
func freePort() (int, error) {
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		return 0, err
	}

	defer func() { _ = l.Close() }()

	addr, ok := l.Addr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("no TCP address")
	}

	return addr.Port, nil
}

// waitUp waits until the URL answers 200, for up to 60 seconds.
func waitUp(u string) error {
	for range 120 {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, u, nil)
		if err != nil {
			return err
		}

		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}

		time.Sleep(500 * time.Millisecond)
	}

	return fmt.Errorf("the site did not start: %s", u)
}
