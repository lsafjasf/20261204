// Package httpapi exposes long-task executor state over HTTP using only the
// standard library net/http server.
package httpapi

import (
	"encoding/json"
	"net/http"

	"longtask/internal/lease"
	"longtask/internal/task"
)

// Server wires the task service and lease manager into HTTP handlers.
type Server struct {
	Tasks  *task.Service
	Leases *lease.Manager
}

// Handler returns the routed http.Handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /tasks", s.createTask)
	mux.HandleFunc("GET /tasks", s.listTasks)
	mux.HandleFunc("GET /tasks/{id}", s.getTask)
	mux.HandleFunc("POST /tasks/{id}/cancel", s.cancelTask)
	mux.HandleFunc("GET /tasks/{id}/lease", s.getLease)
	mux.HandleFunc("GET /tasks/{id}/takeovers", s.getTakeovers)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	return mux
}

func (s *Server) createTask(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID    string   `json:"id"`
		Steps []string `json:"steps"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	doc, err := s.Tasks.Create(body.ID, body.Steps)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, doc)
}

func (s *Server) listTasks(w http.ResponseWriter, r *http.Request) {
	ids, err := s.Tasks.List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if ids == nil {
		ids = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"task_ids": ids})
}

func (s *Server) getTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	doc, err := s.Tasks.Get(id)
	if err != nil {
		s.writeTaskError(w, err)
		return
	}
	var takeovers []lease.TakeoverRecord
	if takeovers, err = s.Leases.Takeovers(id); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	view := TaskView{Task: doc, Takeovers: takeovers}
	if wantsHTML(r) {
		renderStatusPage(w, view)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) cancelTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Reason string `json:"reason"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	if body.Reason == "" {
		body.Reason = "user requested cancellation"
	}
	before, err := s.Tasks.Get(id)
	if err != nil {
		s.writeTaskError(w, err)
		return
	}
	pending := len(before.PendingSteps())
	doc, err := s.Tasks.Cancel(id, body.Reason)
	if err != nil {
		s.writeTaskError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"task_id": id, "status": doc.Status,
		"canceled_pending_steps": pending,
	})
}

func (s *Server) getLease(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	doc, err := s.Leases.Get(id)
	if err != nil {
		if err == lease.ErrLeaseNotFound {
			writeError(w, http.StatusNotFound, err)
			return
		}
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

func (s *Server) getTakeovers(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	records, err := s.Leases.Takeovers(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if records == nil {
		records = []lease.TakeoverRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"task_id": id, "takeovers": records})
}

func (s *Server) writeTaskError(w http.ResponseWriter, err error) {
	if err == task.ErrTaskNotFound {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeError(w, http.StatusInternalServerError, err)
}

func wantsHTML(r *http.Request) bool {
	accept := r.Header.Get("Accept")
	return len(accept) > 0 && containsHTML(accept)
}

func containsHTML(accept string) bool {
	for i := 0; i+len("text/html") <= len(accept); i++ {
		if accept[i:i+len("text/html")] == "text/html" {
			return true
		}
	}
	return false
}
