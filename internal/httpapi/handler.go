// Package httpapi exposes the budget page and JSON access-layer endpoints.
package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"example.com/modelbudget/internal/access"
	"example.com/modelbudget/internal/budget"
	"example.com/modelbudget/internal/model"
)

const maxJSONBody = 16 << 20

// Server contains the HTTP handlers.
type Server struct {
	service *access.Service
}

// New builds the handler tree.
func New(service *access.Service) (http.Handler, error) {
	if service == nil {
		return nil, fmt.Errorf("httpapi: service is required")
	}
	s := &Server{service: service}
	return s.middleware(s.routes()), nil
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/budget", http.StatusSeeOther)
	})
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /v1/models", s.handleModels)
	mux.HandleFunc("POST /v1/budget", s.handleBudgetJSON)
	mux.HandleFunc("POST /v1/chat", s.handleChat)
	mux.HandleFunc("GET /v1/fragments", s.handleFragments)
	mux.HandleFunc("GET /v1/cache", s.handleCache)
	mux.HandleFunc("GET /mock/token-samples", s.handleTokenSamples)
	mux.HandleFunc("GET /budget", s.handleBudgetPage)
	mux.HandleFunc("POST /budget", s.handleBudgetForm)
	return mux
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		defer func() {
			if recovered := recover(); recovered != nil {
				writeJSON(w, http.StatusInternalServerError, apiError{
					Error: "internal server error", Code: "internal",
				})
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "source": "httpapi:local"})
}

func (s *Server) handleBudgetJSON(w http.ResponseWriter, r *http.Request) {
	req, status, err := decodeChatRequest(w, r)
	if err != nil {
		writeJSON(w, status, apiError{Error: err.Error(), Code: "invalid_request"})
		return
	}
	evaluation, err := s.service.Evaluate(req)
	if err != nil {
		s.writeServiceError(w, err, false)
		return
	}
	setBudgetHeaders(w, evaluation.Report)
	writeJSON(w, http.StatusOK, evaluation)
}

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	req, status, err := decodeChatRequest(w, r)
	if err != nil {
		writeJSON(w, status, apiError{Error: err.Error(), Code: "invalid_request"})
		return
	}
	result, err := s.service.Send(r.Context(), req)
	if err != nil {
		s.writeServiceError(w, err, true)
		return
	}
	setBudgetHeaders(w, result.Budget)
	writeJSON(w, http.StatusOK, result)
}

func decodeChatRequest(w http.ResponseWriter, r *http.Request) (model.ChatRequest, int, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	decoder := json.NewDecoder(r.Body)
	var req model.ChatRequest
	if err := decoder.Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return model.ChatRequest{}, http.StatusRequestEntityTooLarge,
				fmt.Errorf("request body exceeds %d bytes", maxJSONBody)
		}
		return model.ChatRequest{}, http.StatusBadRequest, fmt.Errorf("invalid JSON: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return model.ChatRequest{}, http.StatusBadRequest, fmt.Errorf("request body must contain one JSON object")
	}
	return req, http.StatusOK, nil
}

type apiError struct {
	Error   string `json:"error"`
	Code    string `json:"code"`
	Details any    `json:"details,omitempty"`
}

func (s *Server) writeServiceError(w http.ResponseWriter, err error, send bool) {
	var over *access.OverLimitError
	if send && errors.As(err, &over) {
		setBudgetHeaders(w, over.Report)
		writeJSON(w, http.StatusRequestEntityTooLarge, apiError{
			Error: over.Error(), Code: "context_window_exceeded",
			Details: map[string]any{
				"report":           over.Report,
				"stored_fragments": over.StoredFragments,
			},
		})
		return
	}
	var output *budget.OutputLimitError
	if errors.As(err, &output) {
		writeJSON(w, http.StatusBadRequest, apiError{
			Error: output.Error(), Code: "output_limit",
			Details: map[string]any{
				"model": output.Model, "requested": output.Requested, "max": output.Max,
			},
		})
		return
	}
	var unknown *model.UnknownModelError
	if errors.As(err, &unknown) {
		writeJSON(w, http.StatusBadRequest, apiError{
			Error: unknown.Error(), Code: "unknown_model",
			Details: map[string]any{"available": unknown.Available},
		})
		return
	}
	var validation *model.ValidationError
	if errors.As(err, &validation) {
		writeJSON(w, http.StatusBadRequest, apiError{
			Error: validation.Error(), Code: "invalid_request",
			Details: map[string]any{"field": validation.Field},
		})
		return
	}
	var storeErr *access.StoreError
	if errors.As(err, &storeErr) {
		writeJSON(w, http.StatusInternalServerError, apiError{
			Error: "failed to persist budget state", Code: "state_write_failed",
		})
		return
	}
	writeJSON(w, http.StatusInternalServerError, apiError{
		Error: "internal provider error", Code: "internal",
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func setBudgetHeaders(w http.ResponseWriter, report budget.Report) {
	w.Header().Set("X-Budget-Request-Id", report.RequestID)
	w.Header().Set("X-Budget-Model", report.Model.ID)
	w.Header().Set("X-Budget-Tokenizer", report.Tokenizer.ID+"@"+report.Tokenizer.Version)
	w.Header().Set("X-Budget-Context-Window", fmt.Sprintf("%d", report.ContextWindow))
}
