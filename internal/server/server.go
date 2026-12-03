// Package server wires the retrieval engine and lock store to an HTTP API.
// The cross-language page is a static client of these JSON endpoints.
package server

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"time"

	"xling/internal/glossary"
	"xling/internal/langdetect"
	"xling/internal/retrieval"
	"xling/internal/termlock"
)

//go:embed web/*
var webFS embed.FS

// Server holds shared dependencies.
type Server struct {
	engine   *retrieval.Engine
	locks    *termlock.Store
	glossary glossary.Versioned
	now      func() time.Time
}

// New builds the HTTP handler tree.
func New(engine *retrieval.Engine, locks *termlock.Store, g glossary.Versioned) http.Handler {
	s := &Server{
		engine:   engine,
		locks:    locks,
		glossary: g,
		now:      time.Now,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/search", s.handleSearch)
	mux.HandleFunc("POST /api/rerun/{queryId}", s.handleRerun)
	mux.HandleFunc("GET /api/conflicts", s.handleConflicts)
	mux.HandleFunc("GET /api/locks", s.handleListLocks)
	mux.HandleFunc("POST /api/locks", s.handleUpsertLock)
	mux.HandleFunc("DELETE /api/locks", s.handleDeleteLock)
	mux.HandleFunc("GET /api/glossary", s.handleGlossary)
	mux.HandleFunc("GET /api/health", s.handleHealth)

	static, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /", http.FileServer(http.FS(static)))

	return withJSONErrors(mux)
}

type searchRequest struct {
	Query    string            `json:"query"`
	Language langdetect.Code   `json:"language,omitempty"`
	Targets  []langdetect.Code `json:"targets,omitempty"`
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	var req searchRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if req.Query == "" {
		writeError(w, http.StatusBadRequest, errors.New("query is required"))
		return
	}
	resp := s.engine.Search(req.Query, req.Language, req.Targets, s.now())
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleRerun(w http.ResponseWriter, r *http.Request) {
	queryID := r.PathValue("queryId")
	resp, ok := s.engine.Rerun(queryID, s.now())
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("query not found: "+queryID))
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleConflicts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"glossaryVersion": s.glossary.Version,
		"conflicts":       s.glossary.Conflicts(),
	})
}

func (s *Server) handleGlossary(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.glossary)
}

func (s *Server) handleListLocks(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"glossaryVersion": s.glossary.Version,
		"locks":           s.locks.List(s.glossary.Version),
	})
}

type lockRequest struct {
	Term       string          `json:"term"`
	Source     langdetect.Code `json:"source"`
	Target     langdetect.Code `json:"target"`
	LockedText string          `json:"lockedText"`
}

func (s *Server) handleUpsertLock(w http.ResponseWriter, r *http.Request) {
	var req lockRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	lock, err := s.locks.Upsert(req.Term, req.Source, req.Target, req.LockedText, s.glossary.Version, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"glossaryVersion": s.glossary.Version,
		"lock":            lock,
		"locks":           s.locks.List(s.glossary.Version),
	})
}

func (s *Server) handleDeleteLock(w http.ResponseWriter, r *http.Request) {
	var req lockRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.locks.Delete(req.Term, req.Source, req.Target); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, termlock.ErrNotFound) {
			status = http.StatusNotFound
		}
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"glossaryVersion": s.glossary.Version,
		"locks":           s.locks.List(s.glossary.Version),
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func decodeJSON(r *http.Request, dst any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

type errorBody struct {
	Error string `json:"error"`
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, errorBody{Error: err.Error()})
}

func withJSONErrors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				writeError(w, http.StatusInternalServerError, errors.New("internal server error"))
			}
		}()
		next.ServeHTTP(w, r)
	})
}
