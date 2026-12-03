package main

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"
	"time"
)

//go:embed static
var staticFS embed.FS

// Server exposes the deprecation workflow over HTTP. The migration
// page consumes these endpoints.
type Server struct {
	store    *Store
	migrator *Migrator
	router   *Router
}

func NewServer(s *Store, mg *Migrator, r *Router) *Server {
	return &Server{store: s, migrator: mg, router: r}
}

func (srv *Server) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/state", srv.handleState)
	mux.HandleFunc("POST /api/versions", srv.handleAddVersion)
	mux.HandleFunc("POST /api/scan", srv.handleScan)
	mux.HandleFunc("POST /api/plans", srv.handlePlan)
	mux.HandleFunc("POST /api/dependencies/migrate", srv.handleMarkMigrated)
	mux.HandleFunc("POST /api/deprecate", srv.handleDeprecate)
	mux.HandleFunc("POST /api/assign", srv.handleAssign)
	mux.HandleFunc("POST /api/requests", srv.handleRequest)
	pages, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET /", http.FileServer(http.FS(pages)))
	return mux
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return false
	}
	return true
}

func (srv *Server) handleState(w http.ResponseWriter, _ *http.Request) {
	srv.store.View(func(d *storeData) {
		writeJSON(w, http.StatusOK, d)
	})
}

func (srv *Server) handleAddVersion(w http.ResponseWriter, r *http.Request) {
	var v VersionConfig
	if !decode(w, r, &v) {
		return
	}
	v.Status = "active"
	v.CreatedAt = time.Now()
	err := srv.store.Update(func(d *storeData) error {
		d.Versions = append(d.Versions, v)
		return nil
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if v.Kind == "model" {
		srv.router.Assign(v.Name, v.ID)
	}
	writeJSON(w, http.StatusCreated, v)
}

func (srv *Server) handleScan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		VersionID string `json:"versionId"`
		Dir       string `json:"dir"`
	}
	if !decode(w, r, &req) {
		return
	}
	var target *VersionConfig
	srv.store.View(func(d *storeData) {
		for i := range d.Versions {
			if d.Versions[i].ID == req.VersionID {
				target = &d.Versions[i]
			}
		}
	})
	if target == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "version not found"})
		return
	}
	deps, err := NewScanner(*target).ScanDir(req.Dir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	err = srv.store.Update(func(d *storeData) error {
		d.Dependencies = append(d.Dependencies, deps...)
		return nil
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"found": len(deps), "dependencies": deps})
}

func (srv *Server) handlePlan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if !decode(w, r, &req) {
		return
	}
	plan, err := srv.migrator.GeneratePlan(req.From, req.To)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, plan)
}

func (srv *Server) handleMarkMigrated(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := srv.migrator.MarkMigrated(req.ID); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "migrated"})
}

func (srv *Server) handleDeprecate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		VersionID string `json:"versionId"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := srv.migrator.Deprecate(req.VersionID); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deprecated"})
}

func (srv *Server) handleAssign(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model     string `json:"model"`
		VersionID string `json:"versionId"`
	}
	if !decode(w, r, &req) {
		return
	}
	srv.router.Assign(req.Model, req.VersionID)
	writeJSON(w, http.StatusOK, map[string]string{"status": "assigned"})
}

func (srv *Server) handleRequest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RequestID string `json:"requestId"`
		Model     string `json:"model"`
		Prompt    string `json:"prompt"`
	}
	if !decode(w, r, &req) {
		return
	}
	rec, err := srv.router.Handle(req.RequestID, req.Model, req.Prompt)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"record": rec, "rollback": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rec)
}
