// Command xling starts the cross-language retrieval demo server.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"xling/internal/glossary"
	"xling/internal/mock"
	"xling/internal/retrieval"
	"xling/internal/server"
	"xling/internal/termlock"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	lockPath := flag.String("locks", "data/term-locks.json", "JSON file for locked term translations")
	flag.Parse()

	g := glossary.Build(glossary.Seed())
	log.Printf("glossary version: %s (%d entries)", g.Version, len(g.Entries))

	locks, err := termlock.Load(*lockPath)
	if err != nil {
		log.Fatalf("load term locks: %v", err)
	}

	engine := retrieval.New(mock.Corpus(), g, locks)
	handler := server.New(engine, locks, g)

	server := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("cross-language retrieval page: http://localhost%s/", *addr)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("http server: %v", err)
	}
}
