package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"promptgate/internal/store"
)

type Server struct {
	store *store.Store
	mux   *http.ServeMux
}

func New(st *store.Store) *Server {
	s := &Server{store: st, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.health)
	s.mux.HandleFunc("GET /api/templates", s.listTemplates)
	s.mux.HandleFunc("GET /api/templates/{id}", s.getTemplate)
	s.mux.HandleFunc("PUT /api/templates/{id}", s.saveTemplate)
	s.mux.HandleFunc("POST /api/templates/{id}/validate", s.validateTemplate)
	s.mux.HandleFunc("POST /api/templates/{id}/publish", s.publishTemplate)
	s.mux.HandleFunc("GET /api/templates/{id}/releases", s.listReleases)
	s.mux.HandleFunc("GET /api/templates/{id}/releases/{version}", s.getRelease)
	s.mux.HandleFunc("POST /api/templates/{id}/rename", s.renameVariable)
	s.mux.HandleFunc("GET /api/templates/{id}/migrations", s.listMigrations)
	s.mux.HandleFunc("POST /api/templates/{id}/mock", s.simulate)
	s.mux.Handle("GET /", http.FileServer(http.FS(webFS)))
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "storage": s.store.Dir()})
}

func (s *Server) listTemplates(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"templates": s.store.List()})
}

func (s *Server) getTemplate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	t, ok := s.store.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "template not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"template": t, "analysis": s.store.Analyze(t)})
}

func (s *Server) saveTemplate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.store.Get(id); !ok {
		writeError(w, http.StatusNotFound, "template not found")
		return
	}
	var t templatePayload
	if err := decode(r, &t); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	tpl := t.Template
	tpl.ID = id
	if err := validateDraft(tpl); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := s.store.SaveDraft(tpl)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"template": saved, "analysis": s.store.Analyze(saved)})
}

func (s *Server) validateTemplate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	current, ok := s.store.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "template not found")
		return
	}
	tpl := current
	var body templatePayload
	if err := decodeOptional(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.Template.ID != "" || body.Template.Body != "" {
		tpl = body.Template
		tpl.ID = id
	}
	analysis := s.store.Analyze(tpl)
	writeJSON(w, http.StatusOK, map[string]any{"analysis": analysis, "mock": false})
}

func (s *Server) publishTemplate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.store.Get(id); !ok {
		writeError(w, http.StatusNotFound, "template not found")
		return
	}
	var body templatePayload
	if err := decodeOptional(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.Template.Body != "" {
		tpl := body.Template
		tpl.ID = id
		if err := validateDraft(tpl); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if _, err := s.store.SaveDraft(tpl); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	release, analysis, err := s.store.Publish(id)
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "analysis": analysis})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"release": release, "analysis": analysis,
		"releaseFile": "templates/" + id + "/releases/" + release.Version + ".json",
	})
}

func (s *Server) listReleases(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	releases, err := s.store.Releases(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"releases": releases})
}

func (s *Server) getRelease(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	version := r.PathValue("version")
	release, ok := s.store.Release(id, version)
	if !ok {
		writeError(w, http.StatusNotFound, "release not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"release": release})
}

func (s *Server) renameVariable(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		OldName string `json:"oldName"`
		NewName string `json:"newName"`
		Version string `json:"version"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	upd, mig, err := s.store.Rename(id, req.OldName, req.NewName, req.Version)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"template": upd, "migration": mig, "analysis": s.store.Analyze(upd),
		"migrationFile": "templates/" + id + "/migrations/" + mig.Version + ".json",
	})
}

func (s *Server) listMigrations(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	migs, err := s.store.Migrations(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"migrations": migs})
}

func (s *Server) simulate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Scenario string `json:"scenario"`
	}
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.store.Simulate(id, req.Scenario)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func decode(r *http.Request, v any) error {
	return decodeBody(r, v, false)
}

func decodeOptional(r *http.Request, v any) error {
	return decodeBody(r, v, true)
}

func decodeBody(r *http.Request, v any, optional bool) error {
	r.Body = io.NopCloser(io.LimitReader(r.Body, 4<<20))
	dec := json.NewDecoder(r.Body)
	err := dec.Decode(v)
	if errors.Is(err, io.EOF) && optional {
		return nil
	}
	if err != nil {
		return errors.New("invalid JSON body: " + err.Error())
	}
	if dec.More() {
		return errors.New("request body must contain a single JSON object")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": strings.TrimSpace(msg)})
}
