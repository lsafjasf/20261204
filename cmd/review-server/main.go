package main

import (
	"flag"
	"log"
	"net/http"

	"multilingual-review/internal/review"
	"multilingual-review/internal/server"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	dataDir := flag.String("data", "data", "directory for JSON data files")
	flag.Parse()

	store := review.NewStore(*dataDir)
	if err := review.EnsureSeed(store); err != nil {
		log.Fatalf("seed data: %v", err)
	}
	engine := review.NewEngine(store, review.DefaultThresholds())
	srv := server.New(engine, store)

	log.Printf("multilingual review server listening on %s (data=%s)", *addr, *dataDir)
	if err := http.ListenAndServe(*addr, srv.Mux); err != nil {
		log.Fatal(err)
	}
}
