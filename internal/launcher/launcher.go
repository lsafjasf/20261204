package launcher

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"capabilityrouter/internal/capability"
	"capabilityrouter/internal/mockvendor"
	"capabilityrouter/internal/server"
	"capabilityrouter/internal/store"
)

func Run(args []string) error {
	flags := flag.NewFlagSet("caprouter", flag.ContinueOnError)
	defaultAddr := envOr("CAPROUTER_ADDR", ":8090")
	defaultFile := envOr("CAPROUTER_DEGRADATION_FILE", "data/capability-degradations.json")
	addr := flags.String("addr", defaultAddr, "HTTP listen address")
	degradationFile := flags.String("degradations", defaultFile, "JSON file for missing capabilities and degradation chains")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	registry := capability.NewRegistry()
	degStore, err := store.New(*degradationFile)
	if err != nil {
		return fmt.Errorf("initialize degradation store: %w", err)
	}
	mock := mockvendor.New()
	app := server.New(mock, registry, degStore)

	probeContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	update, err := app.Probe(probeContext)
	cancel()
	if err != nil {
		return fmt.Errorf("initial local mock probe: %w", err)
	}
	models, _, _ := registry.Snapshot()

	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           app.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	shutdown, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-shutdown.Done()
		closeContext, cancelClose := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelClose()
		_ = httpServer.Shutdown(closeContext)
	}()

	log.Printf("capability router listening on %s", *addr)
	log.Printf("local mock probe revision %d: %d models", update.Revision, len(models))
	log.Printf("degradation decisions: %s", degStore.Path())
	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}

func envOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
