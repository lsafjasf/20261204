// Package web exposes the cross-session handover service over net/http with
// server-rendered Chinese pages and a small vanilla-JS action layer. It uses
// only the Go standard library and embedded assets.
package web

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"runtime"
	"strings"

	"handover/internal/domain"
	"handover/internal/handover"
)

// ServiceVersion is the released service version shown in diagnostics.
const ServiceVersion = "1.0.0"

// Application wires the handover service to HTTP routes and embedded pages.
type Application struct {
	svc         *handover.Service
	artifactDir string
	tmpl        *templateSet
}

// NewApplication builds the web application.
func NewApplication(svc *handover.Service, artifactDir string) (*Application, error) {
	ts, err := parseTemplates()
	if err != nil {
		return nil, err
	}
	return &Application{svc: svc, artifactDir: artifactDir, tmpl: ts}, nil
}

// SetArtifactDir overrides the diagnostic result directory (tests).
func (app *Application) SetArtifactDir(dir string) { app.artifactDir = dir }

// Handler registers every route on the standard library mux.
func (app *Application) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", app.handleHealth)
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /", app.handleIndex)
	mux.HandleFunc("GET /handover/{id}", app.handleHandoverPage)
	mux.HandleFunc("GET /export/handover/{id}", app.handleExportHTML)
	mux.Handle("GET /static/", staticHandler())

	mux.HandleFunc("GET /api/sessions", app.handleListSessions)
	mux.HandleFunc("POST /api/sessions", app.handleCreateSession)
	mux.HandleFunc("GET /api/sessions/{id}", app.handleGetSession)
	mux.HandleFunc("POST /api/sessions/{id}/goals", app.handleAddGoal)
	mux.HandleFunc("POST /api/sessions/{id}/context", app.handleAddContext)
	mux.HandleFunc("POST /api/sessions/{id}/memories", app.handleAddMemory)
	mux.HandleFunc("POST /api/sessions/{id}/checkpoints", app.handleAddCheckpoint)
	mux.HandleFunc("POST /api/sessions/{id}/permissions", app.handleAddPermission)

	mux.HandleFunc("GET /api/packages", app.handleListPackages)
	mux.HandleFunc("POST /api/sessions/{id}/packages", app.handleCreatePackage)
	mux.HandleFunc("GET /api/packages/{id}", app.handleGetPackage)
	mux.HandleFunc("POST /api/packages/{id}/seal", app.handleSealPackage)
	mux.HandleFunc("GET /api/packages/{id}/version-diff", app.handleVersionDiff)
	mux.HandleFunc("POST /api/packages/{id}/confirm", app.handleConfirm)
	mux.HandleFunc("POST /api/packages/{id}/restore", app.handleRestore)
	mux.HandleFunc("GET /api/packages/{id}/page", app.handlePageView)

	mux.HandleFunc("GET /api/audit", app.handleAudit)
	mux.HandleFunc("GET /api/diagnostics", app.handleDiagnostics)
	mux.HandleFunc("POST /api/diagnostics/export", app.handleExport)

	return logRequests(mux)
}

func (app *Application) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"service": "cross-session-handover",
		"version": ServiceVersion,
		"go":      runtime.Version(),
	})
}

// principalFromHeaders maps X-Actor-Role / X-Actor-Id to a principal. When no
// headers are present the call is treated as a console operator so curl
// smoke checks work without identity setup.
func principalFromHeaders(r *http.Request) domain.Principal {
	role := domain.ActorRole(strings.TrimSpace(r.Header.Get("X-Actor-Role")))
	id := strings.TrimSpace(r.Header.Get("X-Actor-Id"))
	switch role {
	case domain.RoleSource, domain.RoleReceiver, domain.RoleOperator:
		if id == "" {
			id = string(role) + "-default"
		}
		return domain.Principal{Role: role, ID: id}
	default:
		if id == "" {
			id = "console"
		}
		return domain.Principal{Role: domain.RoleOperator, ID: id}
	}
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

func decodeBody(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	return dec.Decode(dst)
}

// writeError maps domain/version-gate errors to HTTP status codes and includes
// the version diff report when a re-confirmation gate fired.
func writeError(w http.ResponseWriter, err error) {
	var gate *handover.VersionGateError
	if errors.As(err, &gate) {
		code := "version_reconfirm_required"
		status := http.StatusConflict
		if errors.Is(err, domain.ErrVersionDrift) {
			code = "version_drift"
		}
		writeJSON(w, status, map[string]any{
			"error":       err.Error(),
			"code":        code,
			"versionDiff": gate.Report,
		})
		return
	}
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, domain.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, domain.ErrInvalidArgument):
		status = http.StatusBadRequest
	case errors.Is(err, domain.ErrPermissionDenied):
		status = http.StatusForbidden
	case errors.Is(err, domain.ErrSessionReadOnly),
		errors.Is(err, domain.ErrPackageNotSealed),
		errors.Is(err, domain.ErrConfirmationRequired),
		errors.Is(err, domain.ErrPackageRestored),
		errors.Is(err, domain.ErrVersionReconfirmRequired),
		errors.Is(err, domain.ErrVersionDrift):
		status = http.StatusConflict
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

// logRequests is a minimal request logger.
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
		log.Printf("%s %s", r.Method, r.URL.RequestURI())
	})
}
