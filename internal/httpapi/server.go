// Package httpapi exposes the authorization service over HTTP.
package httpapi

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"authzservice/internal/authz"
)

// Server holds HTTP handlers and the admin/CSRF secrets. Neither secret is
// ever included in a response or model-facing payload.
type Server struct {
	svc        *authz.Service
	adminToken string
	csrfKey    []byte
	logger     *slog.Logger
	mux        *http.ServeMux
}

// New creates the HTTP handler. An empty adminToken disables admin endpoints.
func New(svc *authz.Service, adminToken string, logger *slog.Logger) (*Server, error) {
	if svc == nil {
		return nil, errors.New("httpapi: service is required")
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	csrfKey := make([]byte, 32)
	if _, err := rand.Read(csrfKey); err != nil {
		return nil, fmt.Errorf("httpapi: generate csrf key: %w", err)
	}
	server := &Server{
		svc:        svc,
		adminToken: adminToken,
		csrfKey:    csrfKey,
		logger:     logger,
		mux:        http.NewServeMux(),
	}
	server.routes()
	return server, nil
}

// Handler returns the API with security headers applied.
func (s *Server) Handler() http.Handler {
	return s.securityHeaders(s.mux)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /", s.handleIndex)
	s.mux.HandleFunc("GET /v1/least-privilege", s.handleLeastPrivilege)
	s.mux.HandleFunc("GET /v1/context/grants", s.handleContextGrants)
	s.mux.HandleFunc("POST /v1/tools/invoke", s.handleInvoke)
	s.mux.HandleFunc("POST /v1/tasks", s.handleCreateTask)
	s.mux.HandleFunc("GET /v1/tasks/{task_id}", s.handleGetTask)
	s.mux.HandleFunc("POST /v1/tasks/{task_id}/steps/{step}/run", s.handleRunStep)
	s.mux.HandleFunc("POST /v1/admin/revocations", s.handleAdminRevoke)
	s.mux.HandleFunc("GET /v1/admin/revocations", s.handleAdminRevocations)
	s.mux.HandleFunc("GET /auth/authorize", s.handleAuthorizePage)
	s.mux.HandleFunc("POST /auth/revoke", s.handleSelfRevoke)
	s.mux.HandleFunc("GET /auth/verify", s.handleVerify)
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Cache-Control", "no-store")
		if strings.HasPrefix(r.URL.Path, "/auth/") {
			w.Header().Set("Content-Security-Policy",
				"default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		s.problem(w, r, http.StatusNotFound, "not_found", fmt.Errorf("%w: path", authz.ErrNotFound))
		return
	}
	s.writeHTML(w, http.StatusOK, indexHTML)
}

func (s *Server) handleLeastPrivilege(w http.ResponseWriter, r *http.Request) {
	action := r.URL.Query().Get("action")
	suggestion, err := s.svc.SuggestLeastPrivilege(action)
	if err != nil {
		s.problem(w, r, statusFor(err), codeFor(err), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"source":          "local_mock",
		"least_privilege": suggestion,
	})
}

func (s *Server) handleContextGrants(w http.ResponseWriter, r *http.Request) {
	userID := r.URL.Query().Get("user_id")
	tenantID := r.URL.Query().Get("tenant_id")
	views, err := s.svc.Context(userID, tenantID)
	if err != nil {
		s.problem(w, r, statusFor(err), codeFor(err), err)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"grants": views,
		"note":   "credential references and secrets are never included in model context",
	})
}

func (s *Server) handleInvoke(w http.ResponseWriter, r *http.Request) {
	var req authz.InvokeRequest
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.problem(w, r, http.StatusBadRequest, "invalid_json", err)
		return
	}
	result, err := s.svc.Invoke(r.Context(), req)
	if err != nil {
		s.problem(w, r, statusFor(err), codeFor(err), err)
		return
	}
	s.writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	var req authz.CreateTaskRequest
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.problem(w, r, http.StatusBadRequest, "invalid_json", err)
		return
	}
	task, err := s.svc.CreateTask(req)
	if err != nil {
		s.problem(w, r, statusFor(err), codeFor(err), err)
		return
	}
	s.writeJSON(w, http.StatusCreated, task)
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	task, err := s.svc.GetTask(r.PathValue("task_id"))
	if err != nil {
		s.problem(w, r, statusFor(err), codeFor(err), err)
		return
	}
	s.writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleRunStep(w http.ResponseWriter, r *http.Request) {
	index, err := strconv.Atoi(r.PathValue("step"))
	if err != nil {
		s.problem(w, r, http.StatusBadRequest, "invalid_step", fmt.Errorf("%w: step index", authz.ErrValidation))
		return
	}
	result, err := s.svc.RunStep(r.Context(), r.PathValue("task_id"), index)
	if err != nil {
		s.problem(w, r, statusFor(err), codeFor(err), err)
		return
	}
	s.writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleAdminRevoke(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		s.unauthorized(w)
		return
	}
	var req struct {
		GrantID string `json:"grant_id"`
		Reason  string `json:"reason"`
		Actor   string `json:"actor"`
	}
	if err := s.decodeJSON(w, r, &req); err != nil {
		s.problem(w, r, http.StatusBadRequest, "invalid_json", err)
		return
	}
	if req.Actor == "" {
		req.Actor = "admin"
	}
	record, err := s.svc.Revoke(req.GrantID, req.Reason, req.Actor)
	if err != nil {
		s.problem(w, r, statusFor(err), codeFor(err), err)
		return
	}
	s.writeJSON(w, http.StatusOK, record)
}

func (s *Server) handleAdminRevocations(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		s.unauthorized(w)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"revocations": s.svc.Revocations()})
}

func (s *Server) isAdmin(r *http.Request) bool {
	if s.adminToken == "" {
		return false
	}
	header := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return false
	}
	provided := strings.TrimPrefix(header, prefix)
	return subtle.ConstantTimeCompare([]byte(provided), []byte(s.adminToken)) == 1
}

func (s *Server) unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="authorization-admin"`)
	s.writeJSON(w, http.StatusUnauthorized, errorBody{Error: errorDetail{
		Code: "unauthorized", Message: "admin bearer token required",
	}})
}

func (s *Server) decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return fmt.Errorf("invalid JSON body: trailing data")
	}
	return nil
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type errorBody struct {
	Error errorDetail `json:"error"`
}

func (s *Server) problem(w http.ResponseWriter, r *http.Request, status int, code string, err error) {
	message := s.svc.Vault().Redact(err.Error())
	if status >= http.StatusInternalServerError {
		s.logger.Error("request_failed", "path", r.URL.Path, "error", message)
		message = "internal server error"
	}
	s.writeJSON(w, status, errorBody{Error: errorDetail{Code: code, Message: message}})
}

func codeFor(err error) string {
	switch {
	case errors.Is(err, authz.ErrValidation):
		return "invalid_request"
	case errors.Is(err, authz.ErrNotFound):
		return "not_found"
	case errors.Is(err, authz.ErrConflict):
		return "conflict"
	case errors.Is(err, authz.ErrRevoked):
		return "authorization_revoked"
	case errors.Is(err, authz.ErrScope):
		return "insufficient_scope"
	case errors.Is(err, authz.ErrAuthorization):
		return "authorization_denied"
	case errors.Is(err, authz.ErrCredential):
		return "credential_denied"
	case errors.Is(err, authz.ErrForbidden):
		return "forbidden"
	default:
		return "internal_error"
	}
}

func statusFor(err error) int {
	switch {
	case errors.Is(err, authz.ErrValidation):
		return http.StatusBadRequest
	case errors.Is(err, authz.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, authz.ErrConflict):
		return http.StatusConflict
	case errors.Is(err, authz.ErrRevoked), errors.Is(err, authz.ErrScope),
		errors.Is(err, authz.ErrAuthorization), errors.Is(err, authz.ErrCredential),
		errors.Is(err, authz.ErrForbidden):
		return http.StatusForbidden
	default:
		return http.StatusInternalServerError
	}
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	if err := encoder.Encode(value); err != nil {
		s.logger.Error("encode_response", "error", err)
	}
}

func (s *Server) writeHTML(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if _, err := w.Write(body); err != nil {
		s.logger.Error("write_html", "error", err)
	}
}
