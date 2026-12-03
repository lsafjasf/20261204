// Command handover runs the cross-session handover package service. All
// state lives in local JSON files; model/tool version data comes from a
// local mock. Only the Go 1.24 standard library is used.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"handover/internal/handover"
	"handover/internal/web"
)

func main() {
	dataDir := flag.String("data", envOr("HANDOVER_DATA_DIR", "./data"), "directory for JSON persistence files")
	artifactDir := flag.String("artifacts", envOr("HANDOVER_ARTIFACT_DIR", "./artifacts"), "directory for the diagnostic handover page data result")
	addr := flag.String("addr", envOr("HANDOVER_ADDR", ":8080"), "HTTP listen address")
	uid := flag.String("uid", "4-0060", "feedback job UID labelled on seeded sessions")
	seed := flag.Bool("seed", true, "seed the local-mock demo scenario on first run")
	flag.Parse()

	svc, err := handover.NewService(*dataDir, handover.WithUID(*uid))
	if err != nil {
		log.Fatalf("open service: %v", err)
	}
	if *seed {
		if err := svc.SeedDemoIfEmpty(); err != nil {
			log.Fatalf("seed demo data: %v", err)
		}
	}

	app, err := web.NewApplication(svc, *artifactDir)
	if err != nil {
		log.Fatalf("build web application: %v", err)
	}
	if result, err := app.ExportLatest(); err != nil {
		log.Printf("warning: initial handover page export failed: %v", err)
	} else {
		log.Printf("diagnostic handover result written: %s", result.JSONPath)
	}

	handler := app.Handler()
	listener, actualAddr, err := listenWithFallback(*addr)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}
	listenURL := "http://" + displayAddr(actualAddr)
	writeServerAddr(*dataDir, listenURL)
	server := &http.Server{
		Addr:              actualAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	serverErrors := make(chan error, 1)
	go func() {
		log.Printf("cross-session handover service listening on %s", listenURL)
		log.Printf("HANDOVER_LISTEN_URL=%s", listenURL)
		serverErrors <- server.Serve(listener)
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
	log.Println("handover service stopped")
}

// listenWithFallback binds addr; when the requested port is already in use it
// binds a random localhost port so local verification can always start.
func listenWithFallback(addr string) (net.Listener, string, error) {
	ln, err := net.Listen("tcp", addr)
	if err == nil {
		return ln, ln.Addr().String(), nil
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) && errors.Is(opErr.Err, syscall.EADDRINUSE) {
		log.Printf("address %s in use, falling back to a random free port", addr)
		ln2, err2 := net.Listen("tcp", "127.0.0.1:0")
		if err2 != nil {
			return nil, "", err2
		}
		return ln2, ln2.Addr().String(), nil
	}
	return nil, "", err
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// displayAddr renders a listener address as a browser-friendly host:port.
func displayAddr(addr string) string {
	if strings.HasPrefix(addr, "[::]:") {
		return "localhost:" + strings.TrimPrefix(addr, "[::]:")
	}
	return addr
}

// writeServerAddr persists the effective listen URL so external verification
// scripts can discover the port even when the default address was occupied.
func writeServerAddr(dataDir, listenURL string) {
	if dataDir == "" {
		return
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		log.Printf("warning: cannot create data dir for server.addr: %v", err)
		return
	}
	if err := os.WriteFile(filepath.Join(dataDir, "server.addr"), []byte(listenURL+"\n"), 0o644); err != nil {
		log.Printf("warning: cannot write server.addr: %v", err)
	}
}
