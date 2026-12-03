// Command docgroupd serves document grouping results over HTTP. Grouping only
// uses the Go 1.24 standard library; retrieval hits and key evidence come from
// local mock files.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"docgroup/internal/docgroup"
	"docgroup/internal/httpapi"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	docsPath := flag.String("docs", "data/mock/documents.json", "local mock retrieval hits")
	evidencePath := flag.String("evidence", "data/mock/evidence.json", "local mock key evidence")
	dataDir := flag.String("data-dir", "data/runtime", "directory for index source and split JSON files")
	flag.Parse()

	evidence, err := docgroup.NewMockEvidenceProvider(*evidencePath)
	if err != nil {
		log.Fatalf("load evidence mock: %v", err)
	}
	store := docgroup.NewStore(*dataDir)
	service := docgroup.NewService(
		docgroup.FileDocumentSource{Path: *docsPath},
		evidence,
		store,
	)

	handler := httpapi.NewHandler(service)
	server := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("docgroupd listening on %s (sources=%s, splits=%s)",
		*addr, store.SourcesPath(), store.SplitsPath())
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server: %v", err)
	}
}
