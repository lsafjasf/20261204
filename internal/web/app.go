// Package web exposes the workflow upgrade system over net/http with a
// single-page, dependency-free control panel.
package web

import (
	"net/http"

	"wfupgrade/internal/engine"
	"wfupgrade/internal/migration"
	"wfupgrade/internal/mock"
	"wfupgrade/internal/store"
)

// Application wires the store, engine and migration service to HTTP routes.
type Application struct {
	Store     *store.Store
	Engine    *engine.Engine
	Migration *migration.Service
}

// NewApplication builds the web application.
func NewApplication(dataStore *store.Store, workflowEngine *engine.Engine) *Application {
	return &Application{
		Store:     dataStore,
		Engine:    workflowEngine,
		Migration: migration.New(dataStore),
	}
}

// Handler registers every route on the standard library mux.
func (app *Application) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /", app.handleIndex)
	mux.Handle("GET /static/", StaticHandler())
	mux.HandleFunc("GET /api/workflows", app.handleWorkflows)
	mux.HandleFunc("GET /api/workflows/{id}/versions", app.handleVersions)
	mux.HandleFunc("GET /api/definitions/{id}/{version}", app.handleDefinition)
	mux.HandleFunc("POST /api/workflows/{id}/mock-upgrade", app.handleMockUpgrade)
	mux.HandleFunc("POST /api/workflows/{id}/upgrades/preview", app.handleCustomPreview)
	mux.HandleFunc("GET /api/diff/{id}/from/{from}/to/{to}", app.handleDiff)

	mux.HandleFunc("GET /api/instances", app.handleListInstances)
	mux.HandleFunc("POST /api/workflows/{id}/instances", app.handleStartInstance)
	mux.HandleFunc("POST /api/instances/{id}/pause", app.handlePause)
	mux.HandleFunc("POST /api/instances/{id}/resume", app.handleResume)

	mux.HandleFunc("GET /api/simulations", app.handleListSimulations)
	mux.HandleFunc("GET /api/simulations/{id}", app.handleGetSimulation)
	mux.HandleFunc("POST /api/simulations/{id}/apply", app.handleApplySimulation)

	mux.HandleFunc("GET /api/manual-tasks", app.handleListTasks)
	mux.HandleFunc("POST /api/manual-tasks/{id}/resolve", app.handleResolveTask)

	mux.HandleFunc("GET /api/history", app.handleHistory)

	return mux
}

// WorkflowID is the seeded mocked workflow identifier.
const WorkflowID = mock.WorkflowID
