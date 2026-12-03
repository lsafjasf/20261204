package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"privacygate/internal/model"
	"privacygate/internal/policy"
)

// Handler exposes the privacy pipeline over HTTP using only net/http.
type Handler struct {
	service *Service
	mux     *http.ServeMux
}

func NewHandler(service *Service) *Handler {
	h := &Handler{service: service, mux: http.NewServeMux()}
	h.routes()
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) routes() {
	h.mux.HandleFunc("GET /healthz", h.health)
	h.mux.HandleFunc("POST /v1/preview", h.preview)
	h.mux.HandleFunc("POST /v1/chat", h.chat)
	h.mux.HandleFunc("GET /v1/policies", h.listPolicies)
	h.mux.HandleFunc("POST /v1/policies/reload", h.reloadPolicies)
	h.mux.HandleFunc("GET /v1/audit", h.audit)
	h.mux.Handle("GET /", http.FileServer(http.Dir("web")))
}

func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) preview(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeChatRequest(w, r)
	if !ok {
		return
	}
	payload, report, err := h.service.Preview(req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sanitizedPayload": payload,
		"report":           report,
		"wouldCallModel":   report.OK,
	})
}

func (h *Handler) chat(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeChatRequest(w, r)
	if !ok {
		return
	}
	resp, err := h.service.Chat(req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) listPolicies(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"policies": h.service.Policies()})
}

func (h *Handler) reloadPolicies(w http.ResponseWriter, _ *http.Request) {
	result, err := h.service.UpgradePolicies()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) audit(w http.ResponseWriter, _ *http.Request) {
	records, err := h.service.AuditRecords()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"records": records})
}

func decodeChatRequest(w http.ResponseWriter, r *http.Request) (model.ChatRequest, bool) {
	var req model.ChatRequest
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body: " + err.Error()})
		return req, false
	}
	if req.Model == "" || req.Purpose == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "model and purpose are required"})
		return req, false
	}
	return req, true
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, policy.ErrNoPolicy):
		status = http.StatusNotFound
	case errors.Is(err, ErrSanitizationFailed):
		status = http.StatusUnprocessableEntity
	case errors.Is(err, policy.ErrInvalidPolicy):
		status = http.StatusUnprocessableEntity
	}
	log.Printf("request failed: %v", err)
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("write response: %v", err)
	}
}
