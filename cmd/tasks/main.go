// Command tasks reads and changes the tracker at tasks.mklv.tech from a
// terminal or an agent thread.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/dmikalova/tasks/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.Run(ctx, os.Args[1:], cli.Env{
		Get: os.Getenv,
		In:  os.Stdin,
		Out: os.Stdout,
		Err: os.Stderr,
	})

	stop()
	os.Exit(code)
}
