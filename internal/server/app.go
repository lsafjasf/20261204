package server

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"capabilityrouter/internal/capability"
	"capabilityrouter/internal/engine"
	"capabilityrouter/internal/provider"
	"capabilityrouter/internal/store"
)

type Drifter interface {
	Drifted() bool
	SetDrift(enabled bool)
}

type session struct {
	Plan      capability.Plan
	Request   capability.Request
	ExpiresAt time.Time
	Persisted bool
}

type App struct {
	vendor   provider.Vendor
	drifter  Drifter
	registry *capability.Registry
	engine   *engine.Engine
	store    *store.Store

	mu       sync.Mutex
	sessions map[string]session
}

func New(vendor provider.Vendor, registry *capability.Registry, degrStore *store.Store) *App {
	drifter, _ := vendor.(Drifter)
	return &App{
		vendor:   vendor,
		drifter:  drifter,
		registry: registry,
		engine:   engine.New(vendor),
		store:    degrStore,
		sessions: make(map[string]session),
	}
}

func (a *App) Probe(ctx context.Context) (capability.ProbeUpdate, error) {
	probed, err := a.vendor.Probe(ctx)
	if err != nil {
		return capability.ProbeUpdate{}, fmt.Errorf("probe local mock provider: %w", err)
	}
	update := a.registry.ApplyProbe(a.vendor.Name(), time.Now().UTC(), probed)
	return update, nil
}

func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", a.handleHealth)
	mux.HandleFunc("GET /api/models", a.handleModels)
	mux.HandleFunc("POST /api/probe", a.handleProbe)
	mux.HandleFunc("POST /api/mock/drift", a.handleDrift)
	mux.HandleFunc("POST /api/negotiate", a.handleNegotiate)
	mux.HandleFunc("POST /api/run", a.handleRun)
	mux.HandleFunc("GET /api/degradations", a.handleDegradations)
	mux.HandleFunc("GET /api/degradations/file", a.handleDegradationFile)
	mux.Handle("GET /assets/", http.StripPrefix("/assets/", http.FileServer(http.FS(webFS))))
	mux.HandleFunc("GET /", a.handleIndex)
	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'")
		next.ServeHTTP(w, r)
	})
}

func (a *App) addSession(plan capability.Plan, req capability.Request, persisted bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.expireSessionsLocked()
	a.sessions[plan.ID] = session{
		Plan:      plan,
		Request:   req,
		ExpiresAt: time.Now().Add(15 * time.Minute),
		Persisted: persisted,
	}
}

func (a *App) getSession(id string) (session, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.expireSessionsLocked()
	item, ok := a.sessions[id]
	return item, ok
}

func (a *App) expireSessionsLocked() {
	now := time.Now()
	for id, item := range a.sessions {
		if item.ExpiresAt.Before(now) {
			delete(a.sessions, id)
		}
	}
}

func (a *App) revalidate(plan capability.Plan, original capability.Request) (capability.Plan, bool, error) {
	revision := a.registry.Revision()
	model, found := a.registry.Lookup(plan.Model.ID)
	if revision == plan.RegistryRevision && found && model.Fingerprint == plan.Model.Fingerprint {
		return plan, false, nil
	}
	next, err := capability.Negotiate(a.registry, original)
	if err != nil {
		return capability.Plan{}, false, err
	}
	return next, true, nil
}
