// Package api exposes the subscription status page and control endpoints
// over HTTP using only the Go standard library (net/http with the enhanced
// ServeMux patterns introduced in Go 1.22+).
package api

import (
	"encoding/json"
	"log"
	"net/http"

	"eventsub/internal/subscriber"
)

type Controller interface {
	Snapshot() subscriber.Status
	Pause()
	Resume()
	TriggerDisconnect()
}

type Server struct {
	controller Controller
	logger     *log.Logger
	mux        *http.ServeMux
}

func New(controller Controller, logger *log.Logger) *Server {
	server := &Server{
		controller: controller,
		logger:     logger,
		mux:        http.NewServeMux(),
	}
	server.mux.HandleFunc("GET /status", server.handleStatus)
	server.mux.HandleFunc("GET /api/status", server.handleAPIStatus)
	server.mux.HandleFunc("POST /api/pause", server.handlePause)
	server.mux.HandleFunc("POST /api/resume", server.handleResume)
	server.mux.HandleFunc("POST /api/disconnect", server.handleDisconnect)
	server.mux.HandleFunc("GET /", server.handlePage)
	return server
}

func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) handleAPIStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.controller.Snapshot())
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	status := s.controller.Snapshot()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(status); err != nil {
		s.logger.Printf("write status: %v", err)
	}
}

func (s *Server) handlePause(w http.ResponseWriter, _ *http.Request) {
	s.controller.Pause()
	writeJSON(w, http.StatusOK, map[string]string{"action": "paused"})
}

func (s *Server) handleResume(w http.ResponseWriter, _ *http.Request) {
	s.controller.Resume()
	writeJSON(w, http.StatusOK, map[string]string{"action": "resumed"})
}

func (s *Server) handleDisconnect(w http.ResponseWriter, _ *http.Request) {
	s.controller.TriggerDisconnect()
	writeJSON(w, http.StatusOK, map[string]string{"action": "disconnect-triggered"})
}

func (s *Server) handlePage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(statusPageHTML))
}

func writeJSON(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write json response: %v", err)
	}
}
