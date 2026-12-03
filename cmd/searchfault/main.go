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

	"searchfault/internal/demo"
	"searchfault/internal/engine"
	"searchfault/internal/mockdata"
	"searchfault/internal/store"
	"searchfault/internal/web"
)

func main() {
	var (
		addr    = flag.String("addr", "127.0.0.1:8080", "HTTP listen address")
		mockDir = flag.String("mock", "mock", "local mock data directory")
		dataDir = flag.String("data", "data", "JSON evidence directory")
		seed    = flag.Bool("seed", false, "seed one fault for each demo scenario")
		repair  = flag.Bool("repair-seeded", false, "automatically repair seeded faults")
	)
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	config, err := mockdata.Load(*mockDir)
	if err != nil {
		logger.Error("load mock data", "error", err)
		os.Exit(1)
	}
	storage, err := store.New(*dataDir)
	if err != nil {
		logger.Error("open evidence store", "error", err)
		os.Exit(1)
	}
	search := engine.New(config)
	app, err := web.New(config, search, storage, logger)
	if err != nil {
		logger.Error("initialize web app", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *repair && !*seed {
		logger.Error("-repair-seeded requires -seed")
		os.Exit(2)
	}
	if *seed {
		results, err := demo.Seed(ctx, config, search, storage, *repair)
		if err != nil {
			logger.Error("seed demo evidence", "error", err)
			os.Exit(1)
		}
		for _, result := range results {
			logger.Info("seeded fault", "fault_id", result.FaultID, "scenario", result.Scenario, "failure", result.Failure, "repaired", result.Repaired)
		}
	}

	server := &http.Server{
		Addr:              *addr,
		Handler:           app.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       90 * time.Second,
	}
	serverErrors := make(chan error, 1)
	go func() {
		logger.Info("search fault lab listening", "url", "http://"+*addr, "mock", *mockDir, "data", *dataDir)
		serverErrors <- server.ListenAndServe()
	}()

	select {
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			logger.Error("HTTP server stopped", "error", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		logger.Info("shutting down")
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown", "error", err)
		_ = server.Close()
	}
	fmt.Fprintln(os.Stdout, "searchfault stopped")
}
