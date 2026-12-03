// Package httpapi exposes the orchestration engine over a small JSON API.
package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/lsafjasf/20261204/retrieval/internal/engine"
	"github.com/lsafjasf/20261204/retrieval/internal/store"
)

type Handler struct {
	engine *engine.Engine
}

func New(eng *engine.Engine) *Handler {
	return &Handler{engine: eng}
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /runs", h.createRun)
	mux.HandleFunc("GET /runs/{id}", h.getRun)
	mux.HandleFunc("POST /runs/{id}/execute", h.execute)
	mux.HandleFunc("GET /runs/{id}/subs/{sub}/hops", h.hops)
	mux.HandleFunc("POST /runs/{id}/subs/{sub}/pages", h.readPage)
	mux.HandleFunc("PUT /runs/{id}/subs/{sub}", h.updateSub)
	mux.HandleFunc("POST /runs/{id}/rerun", h.rerun)
	mux.HandleFunc("POST /runs/{id}/subs/{sub}/undo", h.undo)
}

func (h *Handler) createRun(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID       string `json:"id"`
		Question string `json:"question"`
	}
	if err := decode(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	run, err := h.engine.CreateRun(body.ID, body.Question)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, run)
}

func (h *Handler) getRun(w http.ResponseWriter, r *http.Request) {
	run, err := h.engine.Get(r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (h *Handler) execute(w http.ResponseWriter, r *http.Request) {
	run, err := h.engine.ExecuteRun(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, err)
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (h *Handler) hops(w http.ResponseWriter, r *http.Request) {
	hops, err := h.engine.HopsFor(r.PathValue("id"), r.PathValue("sub"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, hops)
}

func (h *Handler) readPage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Cursor string `json:"cursor"`
	}
	if err := decode(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	hop, err := h.engine.ReadPage(r.Context(), r.PathValue("id"), r.PathValue("sub"), body.Cursor)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, hop)
}

func (h *Handler) updateSub(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text string   `json:"text"`
		Deps []string `json:"deps"`
	}
	if err := decode(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	run, err := h.engine.UpdateSubQuestion(r.PathValue("id"), r.PathValue("sub"), body.Text, body.Deps)
	if errors.Is(err, engine.ErrConflict) {
		writeError(w, http.StatusConflict, err)
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (h *Handler) rerun(w http.ResponseWriter, r *http.Request) {
	run, err := h.engine.RerunBranch(r.Context(), r.PathValue("id"))
	if errors.Is(err, engine.ErrConflict) {
		writeError(w, http.StatusConflict, err)
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (h *Handler) undo(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Reason string `json:"reason"`
	}
	if err := decode(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	record, err := h.engine.UndoResult(r.PathValue("id"), r.PathValue("sub"), body.Reason)
	if errors.Is(err, engine.ErrConflict) {
		writeError(w, http.StatusConflict, err)
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, record)
}

func decode(r *http.Request, target any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(target)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
