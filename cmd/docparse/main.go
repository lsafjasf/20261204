package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"docparse/internal/api"
	"docparse/internal/detection"
	"docparse/internal/mock"
	"docparse/internal/parser"
	"docparse/internal/service"
	"docparse/internal/store"
)

func main() {
	var (
		address = flag.String("addr", "127.0.0.1:8080", "HTTP listen address")
		dataDir = flag.String("data", "data", "directory for JSON state and source objects")
		ingest  = flag.String("ingest", "", "parse one local file, print its result, and exit")
	)
	flag.Parse()

	localMock, err := mock.Start()
	if err != nil {
		log.Fatalf("start local mock: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = localMock.Close(ctx)
	}()

	if err := os.MkdirAll(*dataDir, 0o755); err != nil {
		log.Fatalf("create data directory: %v", err)
	}
	stateStore, err := store.Open(filepath.Join(*dataDir, "state.json"))
	if err != nil {
		log.Fatalf("open state: %v", err)
	}
	mockClient := mock.NewClient(localMock.URL)
	detector := &detection.Detector{Recognizer: mockClient, MockSource: mock.Source}
	registry := parser.NewRegistry()
	svc := service.New(stateStore, detector, registry, mockClient)

	if *ingest != "" {
		if err := ingestFile(svc, *ingest); err != nil {
			log.Fatal(err)
		}
		return
	}

	httpServer := &http.Server{
		Addr:              *address,
		Handler:           api.NewServer(svc).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       70 * time.Second,
		WriteTimeout:      70 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		log.Printf("docparse listening on http://%s", httpServer.Addr)
		log.Printf("local format/compatibility mock: %s", localMock.URL)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("serve HTTP: %v", err)
		}
	}()
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(ctx); err != nil {
		log.Printf("shutdown HTTP server: %v", err)
	}
}

func ingestFile(svc *service.Service, path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("stat input: %w", err)
	}
	if info.Size() > 64<<20 {
		return fmt.Errorf("input exceeds 64 MiB limit")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read input: %w", err)
	}
	view, err := svc.Ingest(context.Background(), filepath.Base(path), data)
	if err != nil {
		return fmt.Errorf("ingest input: %w", err)
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(view); err != nil {
		return fmt.Errorf("encode result: %w", err)
	}
	return nil
}
