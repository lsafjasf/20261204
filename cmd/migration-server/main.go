// Command migration-server runs the embedding migration console API.
// It uses only the Go 1.24 standard library: net/http routing, encoding/json,
// log/slog, context and signal handling.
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

	"embedding-migration/internal/api"
	"embedding-migration/internal/migrate"
)

func main() {
	addr := flag.String("addr", envOr("EMB_MIGRATION_ADDR", ":8080"), "HTTP listen address")
	dataDir := flag.String("data", envOr("EMB_MIGRATION_DATA", "data"), "directory for mapping.json persistence")
	workers := flag.Int("workers", 8, "parallel mock embedding workers")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	svc, err := migrate.New(ctx, migrate.Config{
		DataDir: *dataDir,
		Workers: *workers,
	})
	if err != nil {
		logger.Error("failed to initialize migration service", "error", err)
		os.Exit(1)
	}

	handler := api.New(svc, api.PageHTML, logger).Handler()
	server := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		logger.Info("embedding migration server starting",
			"addr", *addr, "data_dir", *dataDir,
			"mapping", svc.MappingPath(),
			"versions", svc.Registry().IDs(),
			"go", "go1.24-stdlib")
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server failed", "error", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	logger.Info("shutdown signal received, draining HTTP server")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
		os.Exit(1)
	}
	logger.Info("server stopped")
	fmt.Println("bye")
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
