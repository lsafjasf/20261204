package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"promptgate/internal/api"
	"promptgate/internal/store"
)

func main() {
	dataDir := env("DATA_DIR", "data")
	addr := env("ADDR", ":8080")

	st, err := store.New(dataDir)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	seeds, err := store.SeedTemplates()
	if err != nil {
		log.Fatalf("load seeds: %v", err)
	}
	if err := st.LoadOrSeed(seeds); err != nil {
		log.Fatalf("seed store: %v", err)
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           requestLog(api.New(st).Handler()),
		ReadHeaderTimeout: 10 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	log.Printf("promptgate listening on %s (data: %s)", addr, st.Dir())
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("serve: %v", err)
	}
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
	})
}
