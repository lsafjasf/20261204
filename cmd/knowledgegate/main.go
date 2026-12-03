package main

import (
	"log"
	"net/http"
	"os"

	"knowledgegate/internal/archive"
	"knowledgegate/internal/catalog"
	"knowledgegate/internal/httpapi"
	"knowledgegate/internal/recall"
	"knowledgegate/internal/router"
	"knowledgegate/internal/seed"
	"knowledgegate/internal/service"
)

func main() {
	cat := catalog.New(seed.Indexes())
	rtr := router.New(cat, seed.Keywords())
	store := recall.NewMockStore(seed.Docs())

	archiveDir := envOr("ARCHIVE_DIR", "data/archives")
	archives, err := archive.NewStore(archiveDir)
	if err != nil {
		log.Fatalf("init archive store: %v", err)
	}

	svc := service.New(cat, rtr, store, archives)
	server := httpapi.New(svc)

	addr := ":" + envOr("PORT", "8080")
	log.Printf("knowledgegate listening on %s, archives at %s", addr, archiveDir)
	if err := http.ListenAndServe(addr, server); err != nil {
		log.Fatalf("server stopped: %v", err)
	}
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
