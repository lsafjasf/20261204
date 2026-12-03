package main

import (
	"flag"
	"log"
	"net/http"

	"normgate/internal/pipeline"
	"normgate/internal/samples"
	"normgate/internal/server"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	auditDir := flag.String("audit-dir", "data/audit", "directory for audit JSONL files")
	flag.Parse()

	manifest, err := samples.Load()
	if err != nil {
		log.Fatalf("load samples: %v", err)
	}
	pipe, err := pipeline.New(*auditDir)
	if err != nil {
		log.Fatalf("init pipeline: %v", err)
	}
	handler := server.New(pipe, manifest)

	log.Printf("normgate listening on %s (audit: %s)", *addr, pipe.Store().Path())
	if err := http.ListenAndServe(*addr, handler); err != nil {
		log.Fatalf("server stopped: %v", err)
	}
}
