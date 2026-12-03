// Command wfupgrade runs the workflow definition upgrade orchestration
// service. All state lives in local JSON files; no external services are used.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"wfupgrade/internal/engine"
	"wfupgrade/internal/mock"
	"wfupgrade/internal/store"
	"wfupgrade/internal/types"
	"wfupgrade/internal/web"
)

func main() {
	dataDir := flag.String("data", "data", "directory for JSON persistence files")
	addr := flag.String("addr", ":8080", "HTTP listen address")
	seed := flag.Bool("seed", true, "seed the mock v1 workflow and demo instances on first run")
	flag.Parse()

	dataStore, err := store.New(*dataDir)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}

	workflowEngine := engine.New(dataStore, 350*time.Millisecond)
	if *seed {
		if err := seedDemoData(dataStore, workflowEngine); err != nil {
			log.Fatalf("seed demo data: %v", err)
		}
	}

	application := web.NewApplication(dataStore, workflowEngine)
	server := &http.Server{
		Addr:              *addr,
		Handler:           application.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	serverErrors := make(chan error, 1)
	go func() {
		log.Printf("workflow upgrade console listening on http://localhost%s", *addr)
		serverErrors <- server.ListenAndServe()
	}()

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("http server: %v", err)
		}
	case sig := <-signals:
		log.Printf("received %s, shutting down", sig)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("http shutdown: %v", err)
	}
	workflowEngine.Shutdown()
	log.Println("all orchestration goroutines stopped")
}

func seedDemoData(dataStore *store.Store, workflowEngine *engine.Engine) error {
	if _, ok := dataStore.LatestVersion(mock.WorkflowID); ok {
		return nil
	}

	now := time.Now().UTC()
	v1 := mock.SeedV1(now)
	if err := dataStore.SaveDefinition(v1); err != nil {
		return err
	}
	if _, err := dataStore.AppendHistory(types.HistoryEvent{
		Type:       types.EventDefinitionCreated,
		WorkflowID: v1.ID,
		Message:    "seeded initial definition v1",
		Payload:    map[string]any{"version": 1},
	}); err != nil {
		return err
	}

	// Two running instances are pinned to v1 and already partway through,
	// so an upgrade has observable state differences to simulate.
	for range 2 {
		if _, err := workflowEngine.StartInstance(v1.ID, map[string]any{
			"recordCount": 12,
			"source":      "seed",
		}); err != nil {
			return err
		}
	}

	// Let the first node complete so instances are mid-flight at startup.
	time.Sleep(900 * time.Millisecond)
	return nil
}
