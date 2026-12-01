// Command tsundoku starts the Tsundoku library server.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Jeansy91/tsundoku/internal/config"
	"github.com/Jeansy91/tsundoku/internal/db"
	"github.com/Jeansy91/tsundoku/internal/library"
	"github.com/Jeansy91/tsundoku/internal/server"
	"github.com/Jeansy91/tsundoku/web"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	if err := run(); err != nil {
		slog.Error("tsundoku stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}

	database, err := db.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer database.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Scan all libraries at startup and then every ScanInterval. Scans only read new and changed
	// files, so this is cheap for libraries that did not change.
	scanner := &library.Scanner{DB: database, DataDir: cfg.DataDir}
	scans := library.NewManager(ctx, scanner, cfg.ScanInterval)
	go scans.Run(ctx)
	defer func() {
		stop() // cancel running scans, also when the server failed to start
		scans.Wait()
	}()

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           server.New(database, web.Dist(), scans, cfg.DataDir),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	slog.Info("tsundoku listening", "addr", cfg.Addr, "data", cfg.DataDir)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
