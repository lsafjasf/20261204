// Package httpapi exposes the segmentation state over a JSON HTTP API.
// The inspection web page is a static client that only reads these routes.
package httpapi

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"

	"docchunker/internal/service"
	"docchunker/internal/store"
)

//go:embed all:webassets
var webFS embed.FS

type Server struct {
	svc *service.Service
	st  *store.Store
	mux *http.ServeMux
}

func New(svc *service.Service, st *store.Store) *Server {
	s := &Server{svc: svc, st: st, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/state", s.getState)
	s.mux.HandleFunc("GET /api/blocks", s.listBlocks)
	s.mux.HandleFunc("GET /api/blocks/{id}", s.getBlock)
	s.mux.HandleFunc("GET /api/evidence", s.listEvidence)
	s.mux.HandleFunc("GET /api/report", s.getReport)
	s.mux.HandleFunc("POST /api/source", s.postSource)
	s.mux.HandleFunc("POST /api/blocks/{id}/confirm", s.confirmBlock)
	s.mux.HandleFunc("POST /api/blocks/{id}/correct", s.correctBlock)
	s.mux.HandleFunc("POST /api/resegment", s.resegment)
	s.mux.HandleFunc("POST /api/replay", s.replay)

	assets, _ := fs.Sub(webFS, "webassets")
	s.mux.Handle("GET /", http.FileServer(http.FS(assets)))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func (s *Server) getState(w http.ResponseWriter, r *http.Request) {
	st, err := s.st.Load()
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) listBlocks(w http.ResponseWriter, r *http.Request) {
	st, err := s.st.Load()
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, st.Blocks)
}

func (s *Server) getBlock(w http.ResponseWriter, r *http.Request) {
	st, err := s.st.Load()
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	for _, b := range st.Blocks {
		if b.ID == r.PathValue("id") {
			writeJSON(w, http.StatusOK, b)
			return
		}
	}
	writeErr(w, http.StatusNotFound, store.ErrNotFound)
}

func (s *Server) listEvidence(w http.ResponseWriter, r *http.Request) {
	st, err := s.st.Load()
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, st.Evidence)
}

func (s *Server) getReport(w http.ResponseWriter, r *http.Request) {
	st, err := s.st.Load()
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, st.Report)
}
