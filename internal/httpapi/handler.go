// Package httpapi exposes document-group results over HTTP. The result page is
// rendered by callers of these JSON endpoints; the service itself emits no UI.
package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"docgroup/internal/docgroup"
)

// Handler wires the document-group service to HTTP routes.
type Handler struct {
	service *docgroup.Service
	mux     *http.ServeMux
}

// NewHandler registers all routes on a Handler.
func NewHandler(service *docgroup.Service) *Handler {
	h := &Handler{service: service, mux: http.NewServeMux()}
	h.mux.HandleFunc("GET /api/v1/groups", h.listGroups)
	h.mux.HandleFunc("GET /api/v1/groups/{id}", h.getGroup)
	h.mux.HandleFunc("POST /api/v1/groups/{id}/split", h.splitGroup)
	h.mux.HandleFunc("POST /api/v1/splits/{id}/restore", h.restoreSplit)
	h.mux.HandleFunc("GET /api/v1/splits", h.listSplits)
	h.mux.HandleFunc("GET /api/v1/sources", h.listSources)
	h.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	return h
}

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) listGroups(w http.ResponseWriter, r *http.Request) {
	groups, err := h.service.Groups(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": groups, "total": len(groups)})
}

func (h *Handler) getGroup(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	groups, err := h.service.Groups(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	for _, group := range groups {
		if group.GroupID == id {
			writeJSON(w, http.StatusOK, group)
			return
		}
	}
	writeError(w, http.StatusNotFound, errors.New("group not found: "+id))
}

type splitRequest struct {
	Partitions [][]string `json:"partitions"`
	Reason     string     `json:"reason,omitempty"`
}

func (h *Handler) splitGroup(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req splitRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	record, err := h.service.Split(r.Context(), id, req.Partitions, req.Reason)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, record)
}

func (h *Handler) restoreSplit(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	record, err := h.service.Unsplit(id)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, record)
}

func (h *Handler) listSplits(w http.ResponseWriter, r *http.Request) {
	splits, err := h.service.Splits()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"splits": splits, "total": len(splits)})
}

func (h *Handler) listSources(w http.ResponseWriter, r *http.Request) {
	sources, err := h.service.Sources()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": sources, "total": len(sources)})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
