package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"knowledge-freshness/internal/model"
	"knowledge-freshness/internal/sync"
)

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := staticFS.ReadFile("static/index.html")
	if err != nil {
		http.Error(w, "dashboard unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

// handleFreshness serves the data submitted to the freshness page through
// the API: source freshness, last success time and affected documents.
func (s *Server) handleFreshness(w http.ResponseWriter, r *http.Request) {
	state := s.store.Snapshot()
	view := model.FreshnessView{
		GeneratedAt:     s.manager.Now(),
		StaleThresholds: map[string]string{},
		Sources:         state.Sources,
	}
	for _, src := range state.Sources {
		view.StaleThresholds[src.ID] = src.StaleThreshold.String()
	}
	for _, affected := range state.Affected {
		if affected.ResolvedAt == nil {
			view.OpenAffected++
		}
	}
	for _, inc := range state.Incremental {
		if inc.Status == model.IncrementPending {
			view.OpenIncremental++
		}
	}
	writeJSON(w, http.StatusOK, view)
}

// handleRefresh re-runs the threshold evaluation on demand, which is how
// the freshness page submits a fresh evaluation request.
func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	s.manager.RefreshFreshness()
	s.handleFreshness(w, r)
}

func (s *Server) handleListSources(w http.ResponseWriter, r *http.Request) {
	state := s.store.Snapshot()
	writeJSON(w, http.StatusOK, state.Sources)
}

type createSourceRequest struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	SyncInterval   string `json:"sync_interval"`
	StaleThreshold string `json:"stale_threshold"`
}

func (s *Server) handleCreateSource(w http.ResponseWriter, r *http.Request) {
	var req createSourceRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	interval, err := time.ParseDuration(req.SyncInterval)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	threshold, err := time.ParseDuration(req.StaleThreshold)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	src, err := s.manager.AddSource(req.ID, req.Name, interval, threshold)
	if errors.Is(err, sync.ErrInvalid) {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusCreated, src)
}

// handleTriggerSync manually starts a numbered synchronization task.
func (s *Server) handleTriggerSync(w http.ResponseWriter, r *http.Request) {
	sourceID := r.PathValue("id")
	task, err := s.manager.TriggerSync(sourceID, "manual")
	if errors.Is(err, sync.ErrNotFound) {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if errors.Is(err, sync.ErrBusy) {
		writeError(w, http.StatusConflict, err)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	go s.manager.RunTask(context.Background(), task)
	writeJSON(w, http.StatusAccepted, task)
}

func (s *Server) handleAffected(w http.ResponseWriter, r *http.Request) {
	sourceID := r.PathValue("id")
	state := s.store.Snapshot()
	items := make([]*model.AffectedDoc, 0)
	for _, item := range state.Affected {
		if item.SourceID == sourceID {
			items = append(items, item)
		}
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleAllAffected(w http.ResponseWriter, r *http.Request) {
	state := s.store.Snapshot()
	writeJSON(w, http.StatusOK, state.Affected)
}

func (s *Server) handleTasks(w http.ResponseWriter, r *http.Request) {
	state := s.store.Snapshot()
	tasks := state.Tasks
	if sourceID := r.URL.Query().Get("source_id"); sourceID != "" {
		filtered := make([]*model.SyncTask, 0)
		for _, task := range tasks {
			if task.SourceID == sourceID {
				filtered = append(filtered, task)
			}
		}
		tasks = filtered
	}
	writeJSON(w, http.StatusOK, tasks)
}

func (s *Server) handleTask(w http.ResponseWriter, r *http.Request) {
	id, err := int64Path(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	state := s.store.Snapshot()
	for _, task := range state.Tasks {
		if task.ID == id {
			writeJSON(w, http.StatusOK, task)
			return
		}
	}
	writeError(w, http.StatusNotFound, errors.New("task not found"))
}

func (s *Server) handleIncremental(w http.ResponseWriter, r *http.Request) {
	state := s.store.Snapshot()
	writeJSON(w, http.StatusOK, state.Incremental)
}
