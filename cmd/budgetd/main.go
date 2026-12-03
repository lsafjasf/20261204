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

	"example.com/modelbudget/internal/access"
	"example.com/modelbudget/internal/budget"
	"example.com/modelbudget/internal/httpapi"
	"example.com/modelbudget/internal/mockprovider"
	"example.com/modelbudget/internal/model"
	"example.com/modelbudget/internal/state"
)

func main() {
	if err := run(); err != nil {
		slog.Error("budgetd stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	addr := flag.String("addr", envOr("BUDGETD_ADDR", "127.0.0.1:8080"), "HTTP listen address")
	dataDir := flag.String("data", envOr("BUDGETD_DATA_DIR", "./data"), "JSON state directory")
	margin := flag.Int("margin", 1024, "safety reserve tokens")
	flag.Parse()

	registry, err := model.DefaultRegistry()
	if err != nil {
		return err
	}
	store, err := state.Open(*dataDir)
	if err != nil {
		return err
	}
	provider, err := mockprovider.New(registry)
	if err != nil {
		return err
	}
	engine, err := budget.New(registry, store, budget.WithSafetyMargin(*margin))
	if err != nil {
		return err
	}
	service, err := access.New(engine, store, provider)
	if err != nil {
		return err
	}
	handler, err := httpapi.New(service)
	if err != nil {
		return err
	}

	server := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       90 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errCh := make(chan error, 1)
	go func() { errCh <- server.ListenAndServe() }()
	slog.Info("budgetd listening",
		"addr", *addr, "data", *dataDir, "models", len(registry.Models()), "safety_margin", *margin)

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("listen: %w", err)
		}
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	slog.Info("budgetd stopped", "data", *dataDir)
	return nil
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
