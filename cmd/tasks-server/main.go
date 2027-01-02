// Command tasks-server serves the API and the page of the tracker at
// tasks.mklv.tech.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/dmikalova/tasks/internal/config"
	"github.com/dmikalova/tasks/internal/server"
	"github.com/dmikalova/tasks/internal/store"
)

const (
	readHeaderTimeout = 10 * time.Second
	readTimeout       = 60 * time.Second
	shutdownTimeout   = 8 * time.Second
	migrateTimeout    = 60 * time.Second
)

func main() {
	if err := run(); err != nil {
		slog.Error("tasks-server stopped", "error", err)
		os.Exit(1)
	}
}

// devSignIn is set by devsignin.go, which only a build with the tag
// devsignin has.
var devSignIn func(ctx context.Context, opts *server.Options, databaseURL string, log *slog.Logger) error

func run() error {
	secrets := flag.String("secrets", config.DefaultSecretsPath, "the mounted config secret")
	flag.Parse()

	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(log)

	cfg, err := config.Load(*secrets)
	if err != nil {
		return fmt.Errorf("load the configuration: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()

	// The rows of the first model get their docket, tier and order before the
	// server takes a request. The step is idempotent, so each start runs it.
	migrateCtx, cancelMigrate := context.WithTimeout(ctx, migrateTimeout)

	err = db.Migrate(migrateCtx)
	cancelMigrate()

	if err != nil {
		return fmt.Errorf("migrate the data: %w", err)
	}

	opts := server.Options{
		Store:       db,
		AccountData: server.AccountDataVerifier(cfg.AccountDataCallers),
		Logger:      log,
	}

	if devSignIn != nil {
		if err := devSignIn(ctx, &opts, cfg.DatabaseURL, log); err != nil {
			return fmt.Errorf("set up the test sign-in: %w", err)
		}
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           server.New(opts),
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
	}

	errs := make(chan error, 1)

	go func() {
		log.Info("listening", "port", cfg.Port)

		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errs <- err
		}
	}()

	select {
	case err := <-errs:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
		log.Info("shutting down")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shut down: %w", err)
	}

	return nil
}
