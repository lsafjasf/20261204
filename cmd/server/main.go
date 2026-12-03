package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"time"

	"privacygate/internal/api"
	"privacygate/internal/audit"
	"privacygate/internal/cache"
	"privacygate/internal/llm"
	"privacygate/internal/policy"
)

func main() {
	addr := flag.String("addr", envOr("ADDR", ":8080"), "HTTP listen address")
	policyPath := flag.String("policies", envOr("POLICIES_PATH", "configs/policies.json"), "policy JSON file")
	mockPath := flag.String("mock", envOr("MOCK_PATH", "configs/mock_responses.json"), "mock model responses")
	dataDir := flag.String("data", envOr("DATA_DIR", "data"), "directory for cache and audit JSON files")
	flag.Parse()

	store, err := policy.NewStore(*policyPath)
	if err != nil {
		log.Fatalf("load policies: %v", err)
	}
	client, err := llm.NewClient(*mockPath)
	if err != nil {
		log.Fatalf("load mock responses: %v", err)
	}
	cacheStore, err := cache.New(*dataDir + "/cache")
	if err != nil {
		log.Fatalf("init cache: %v", err)
	}
	auditLog, err := audit.New(*dataDir + "/audit.jsonl")
	if err != nil {
		log.Fatalf("init audit log: %v", err)
	}

	service := api.NewService(store, client, cacheStore, auditLog)
	handler := api.NewHandler(service)

	server := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("privacy gateway listening on %s (policies=%s audit=%s)", *addr, *policyPath, auditLog.Path())
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server: %v", err)
	}
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
