// Package web serves the evidence matrix page and its JSON read-back API using
// only the Go standard library (net/http + html/template).
package web

import (
	"embed"
	"encoding/json"
	"net/http"
	"strings"
	"text/template"
	"time"

	"evmat/internal/evidence"
	"evmat/internal/service"
)

//go:embed templates/*.html
var templateFS embed.FS

// Handler exposes the matrix page over HTTP.
type Handler struct {
	Svc *service.Service
	Tpl *template.Template
}

// NewHandler parses the embedded page template.
func NewHandler(svc *service.Service) (*Handler, error) {
	tpl, err := template.New("").Funcs(template.FuncMap{
		"groupLabel": func(g evidence.Stance) string { return evidence.GroupLabel[g] },
		"groups":     func() []evidence.Stance { return evidence.GroupOrder },
		"fmtTime":    func(t time.Time) string { return t.Local().Format("2006-01-02 15:04") },
		"cellKey":    evidence.CellKey,
	}).ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	return &Handler{Svc: svc, Tpl: tpl}, nil
}

// Routes registers every endpoint on the given mux.
func (h *Handler) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /matrix", h.page)
	mux.HandleFunc("GET /api/matrix", h.readBack)
	mux.HandleFunc("GET /api/evidence", h.listEvidence)
	mux.HandleFunc("GET /api/audit", h.audit)
	mux.HandleFunc("POST /api/evidence", h.addEvidence)
	mux.HandleFunc("POST /api/ingest", h.ingest)
	mux.HandleFunc("POST /api/evidence/{id}/confidence", h.markConfidence)
	mux.HandleFunc("POST /api/evidence/{id}/scope", h.markScope)
	mux.HandleFunc("POST /api/evidence/{id}/lock", h.lock)
}

func (h *Handler) page(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.Tpl.ExecuteTemplate(w, "matrix.html", h.Svc.Matrix); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (h *Handler) readBack(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.Svc.Matrix)
}

func (h *Handler) listEvidence(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.Svc.Store.All())
}

func (h *Handler) audit(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.Svc.Store.Audit())
}

func (h *Handler) addEvidence(w http.ResponseWriter, r *http.Request) {
	var in evidence.AddInput
	if err := decodeForm(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	created, err := h.Svc.Store.Add(in)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	refreshed := evidence.RefreshCell(h.Svc.Matrix, h.Svc.Store.All(), time.Now(), nil, created.ID)
	_ = h.Svc.WriteMatrixCache()
	writeJSON(w, http.StatusCreated, map[string]any{"evidence": created, "refreshed_cells": refreshed})
}

func (h *Handler) ingest(w http.ResponseWriter, r *http.Request) {
	conclusion := r.FormValue("conclusion")
	stance := evidence.Stance(r.FormValue("stance"))
	result, err := h.Svc.IngestMock(conclusion, stance)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (h *Handler) markConfidence(w http.ResponseWriter, r *http.Request) {
	result, err := h.Svc.MarkConfidence(r.PathValue("id"), evidence.Confidence(r.FormValue("confidence")))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) markScope(w http.ResponseWriter, r *http.Request) {
	result, err := h.Svc.MarkScope(r.PathValue("id"), r.FormValue("scope"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) lock(w http.ResponseWriter, r *http.Request) {
	locked := r.FormValue("locked") == "true"
	result, err := h.Svc.SetLocked(r.PathValue("id"), locked)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func decodeForm(r *http.Request, in *evidence.AddInput) error {
	if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		return json.NewDecoder(r.Body).Decode(in)
	}
	if err := r.ParseForm(); err != nil {
		return err
	}
	in.Conclusion = r.FormValue("conclusion")
	in.Stance = evidence.Stance(r.FormValue("stance"))
	in.Source = r.FormValue("source")
	in.Title = r.FormValue("title")
	in.Content = r.FormValue("content")
	in.Supersedes = r.FormValue("supersedes")
	in.Confidence = evidence.Confidence(r.FormValue("confidence"))
	in.Scope = r.FormValue("scope")
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
