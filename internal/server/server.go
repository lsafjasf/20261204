package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"text/template"

	"tool-discovery/internal/mockreplay"
	"tool-discovery/internal/registry"
)

type Server struct {
	Registry  *registry.Registry
	Replayer  *mockreplay.Replayer
	PlanDir   string
	Templates *template.Template
	Logger    *slog.Logger
}

func New(reg *registry.Registry, replayer *mockreplay.Replayer, planDir string, templates *template.Template, logger *slog.Logger) *Server {
	return &Server{
		Registry:  reg,
		Replayer:  replayer,
		PlanDir:   planDir,
		Templates: templates,
		Logger:    logger,
	}
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.handleDiscoverPage)
	mux.HandleFunc("GET /api/discover", s.handleDiscover)
	mux.HandleFunc("GET /api/replay", s.handleReplay)
	mux.HandleFunc("POST /api/plans", s.handleCreatePlan)
	mux.HandleFunc("GET /api/plans", s.handleReadback)
	mux.HandleFunc("GET /plans/{id}", s.handlePlanPage)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	return mux
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
