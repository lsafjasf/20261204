// Command retrieval runs the sub-question DAG orchestration service.
// It starts a local mock (decomposition + recall) on 127.0.0.1 and the
// orchestration HTTP API, persisting every hop and undo to JSON files.
package main

import (
	"flag"
	"log"
	"net/http"

	"github.com/lsafjasf/20261204/retrieval/internal/engine"
	"github.com/lsafjasf/20261204/retrieval/internal/httpapi"
	"github.com/lsafjasf/20261204/retrieval/internal/mock"
	"github.com/lsafjasf/20261204/retrieval/internal/store"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP listen address")
	dataDir := flag.String("data", "data/archive", "JSON archive directory")
	gap := flag.String("gap-keywords", "", "comma-separated query keywords that force an empty recall (mock gap)")
	flag.Parse()

	archive, err := store.New(*dataDir)
	if err != nil {
		log.Fatalf("store: %v", err)
	}

	keywords := splitCSV(*gap)
	mockService := mock.New(keywords...)

	// The mock is a real local HTTP server; the engine talks to it over
	// HTTP, keeping the "retrieved from a local mock" boundary explicit.
	mockServer := mock.NewHTTPServer(mockService)
	defer mockServer.Close()
	log.Printf("local mock serving at %s (gap keywords: %v)", mockServer.URL, keywords)

	recall := mock.NewHTTPClient(mockServer.URL)
	eng := engine.New(archive, mockService, recall)

	mux := http.NewServeMux()
	httpapi.New(eng).Register(mux)

	server := &http.Server{Addr: *addr, Handler: withLogging(mux)}
	log.Printf("retrieval API listening on http://%s, archiving to %s", *addr, *dataDir)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func splitCSV(input string) []string {
	out := make([]string, 0)
	current := ""
	for _, char := range input {
		if char == ',' {
			if current != "" {
				out = append(out, current)
			}
			current = ""
			continue
		}
		current += string(char)
	}
	if current != "" {
		out = append(out, current)
	}
	return out
}
