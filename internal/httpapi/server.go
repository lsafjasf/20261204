package httpapi

import (
	"encoding/json"
	"net/http"

	"knowledgegate/internal/catalog"
	"knowledgegate/internal/service"
)

type Server struct {
	svc *service.Service
	mux *http.ServeMux
}

func New(svc *service.Service) *Server {
	s := &Server{svc: svc, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /health", s.health)
	s.mux.HandleFunc("GET /indexes", s.listIndexes)
	s.mux.HandleFunc("POST /query", s.query)
	s.mux.HandleFunc("GET /receipt", s.receiptPage)
	s.mux.HandleFunc("POST /indexes/{id}/switch", s.switchIndex)
	s.mux.HandleFunc("GET /archives", s.listArchives)
	s.mux.HandleFunc("GET /archives/{name}", s.readArchive)
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) listIndexes(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"indexes": s.svc.Indexes()})
}

type queryRequest struct {
	Question string `json:"question"`
	Version  string `json:"version"`
}

func (s *Server) query(w http.ResponseWriter, r *http.Request) {
	var req queryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Question == "" {
		writeError(w, http.StatusBadRequest, "question is required")
		return
	}
	receipt, err := s.svc.Ask(r.Context(), req.Question, req.Version)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, receipt)
}

type switchRequest struct {
	Status   catalog.Status `json:"status"`
	Operator string         `json:"operator"`
}

func (s *Server) switchIndex(w http.ResponseWriter, r *http.Request) {
	var req switchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Status != catalog.StatusOnline && req.Status != catalog.StatusOffline {
		writeError(w, http.StatusBadRequest, "status must be online or offline")
		return
	}
	if req.Operator == "" {
		req.Operator = "anonymous"
	}
	result, err := s.svc.Switch(r.PathValue("id"), req.Status, req.Operator)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) listArchives(w http.ResponseWriter, _ *http.Request) {
	names, err := s.svc.Archives()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"archives": names})
}

func (s *Server) readArchive(w http.ResponseWriter, r *http.Request) {
	entry, err := s.svc.ReadArchive(r.PathValue("name"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
