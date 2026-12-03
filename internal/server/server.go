package server

import (
	"embed"
	"encoding/json"
	"log"
	"net/http"
	"strconv"

	"knowledge-freshness/internal/mock"
	"knowledge-freshness/internal/store"
	"knowledge-freshness/internal/sync"
)

//go:embed static/*
var staticFS embed.FS

// Server exposes the freshness and synchronization HTTP API using only
// the Go standard library net/http mux (Go 1.22+ method/pattern routing).
type Server struct {
	store   *store.Store
	manager *sync.Manager
	remote  *mock.Registry
	mux     *http.ServeMux
}

// New wires the routes to the orchestrator and mock registry.
func New(st *store.Store, manager *sync.Manager, remote *mock.Registry) *Server {
	s := &Server{
		store:   st,
		manager: manager,
		remote:  remote,
		mux:     http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /", s.handleIndex)
	s.mux.HandleFunc("GET /api/freshness", s.handleFreshness)
	s.mux.HandleFunc("POST /api/freshness/evaluate", s.handleRefresh)
	s.mux.HandleFunc("GET /api/sources", s.handleListSources)
	s.mux.HandleFunc("POST /api/sources", s.handleCreateSource)
	s.mux.HandleFunc("POST /api/sources/{id}/sync", s.handleTriggerSync)
	s.mux.HandleFunc("GET /api/sources/{id}/affected", s.handleAffected)
	s.mux.HandleFunc("GET /api/affected", s.handleAllAffected)
	s.mux.HandleFunc("GET /api/tasks", s.handleTasks)
	s.mux.HandleFunc("GET /api/tasks/{id}", s.handleTask)
	s.mux.HandleFunc("GET /api/incremental", s.handleIncremental)
	s.mux.HandleFunc("POST /api/mock/sources/{id}/fail", s.handleMockFail)
	s.mux.HandleFunc("POST /api/mock/sources/{id}/recover", s.handleMockRecover)
	s.mux.HandleFunc("POST /api/mock/sources/{id}/docs", s.handleMockUpsert)
	s.mux.HandleFunc("DELETE /api/mock/sources/{id}/docs/{docId}", s.handleMockDelete)
}

// Handler returns the root HTTP handler.
func (s *Server) Handler() http.Handler {
	return s.mux
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write response: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func decodeJSON(r *http.Request, dst any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	return decoder.Decode(dst)
}

func int64Path(r *http.Request, name string) (int64, error) {
	return strconv.ParseInt(r.PathValue(name), 10, 64)
}
