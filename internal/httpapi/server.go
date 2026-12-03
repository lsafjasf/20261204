// Package httpapi exposes the takeover console as a JSON HTTP API built
// only on the Go standard library. All operator actions go through these
// endpoints; there is no direct file or console manipulation.
package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"takeover/internal/control"
	"takeover/internal/domain"
)

// Server wires the control service to HTTP handlers.
type Server struct {
	svc *control.Service
	mux *http.ServeMux
}

// New builds the routed server.
func New(svc *control.Service) *Server {
	s := &Server{svc: svc, mux: http.NewServeMux()}
	s.routes()
	return s
}

// Handler returns the root http.Handler.
func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) routes() {
	m := s.mux
	m.HandleFunc("GET /healthz", s.health)

	m.HandleFunc("POST /api/sessions", s.createSession)
	m.HandleFunc("GET /api/sessions", s.listSessions)
	m.HandleFunc("GET /api/sessions/{id}", s.getSession)
	m.HandleFunc("GET /api/sessions/{id}/context", s.getContext)

	m.HandleFunc("POST /api/sessions/{id}/takeover", s.takeover)
	m.HandleFunc("POST /api/sessions/{id}/return", s.returnControl)

	m.HandleFunc("POST /api/sessions/{id}/actions", s.recordAction)
	m.HandleFunc("POST /api/sessions/{id}/failures", s.recordFailure)
	m.HandleFunc("POST /api/sessions/{id}/side-effects", s.executeSideEffect)

	m.HandleFunc("POST /api/approvals/{id}/decision", s.decideApproval)
	m.HandleFunc("GET /api/handovers", s.searchHandovers)
	m.HandleFunc("GET /api/plan", s.currentPlan)
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// principalFromHeaders maps the simple console identity headers to a
// domain principal. Unknown roles are rejected.
func principalFromHeaders(r *http.Request) (domain.Principal, error) {
	role := r.Header.Get("X-Actor-Role")
	id := r.Header.Get("X-Actor-Id")
	if role != control.RoleModel && role != control.RoleHuman {
		return domain.Principal{}, errors.New("X-Actor-Role must be 'model' or 'human'")
	}
	if id == "" {
		id = role
	}
	return domain.Principal{Role: role, ID: id}, nil
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if body == nil {
		return
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(body)
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, domain.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, domain.ErrInvalidArgument):
		status = http.StatusBadRequest
	case errors.Is(err, domain.ErrPermissionDenied):
		status = http.StatusForbidden
	case errors.Is(err, domain.ErrHumanInControl),
		errors.Is(err, domain.ErrModelInControl),
		errors.Is(err, domain.ErrNotPending),
		errors.Is(err, domain.ErrRevalidationFailed):
		status = http.StatusConflict
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func decode(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}
