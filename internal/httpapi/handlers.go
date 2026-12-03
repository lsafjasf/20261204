package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"docchunker/internal/store"
)

type sourceRequest struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

type correctRequest struct {
	NewStart int    `json:"newStart"`
	NewEnd   int    `json:"newEnd"`
	Reason   string `json:"reason"`
}

type resegmentRequest struct {
	From int `json:"from"`
	To   int `json:"to"`
}

type replayRequest struct {
	BlockID string `json:"blockId"`
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func (s *Server) postSource(w http.ResponseWriter, r *http.Request) {
	var req sourceRequest
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.Text == "" {
		writeErr(w, http.StatusBadRequest, errors.New("text must not be empty"))
		return
	}
	if req.Name == "" {
		req.Name = "source.md"
	}
	st, err := s.svc.Initialize(req.Name, req.Text)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusCreated, st)
}

func (s *Server) confirmBlock(w http.ResponseWriter, r *http.Request) {
	edge := r.URL.Query().Get("edge")
	if edge != "start" && edge != "end" {
		writeErr(w, http.StatusBadRequest, errors.New("edge must be start or end"))
		return
	}
	cb, err := s.svc.Confirm(r.PathValue("id"), edge)
	if err != nil {
		writeErr(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, cb)
}

func (s *Server) correctBlock(w http.ResponseWriter, r *http.Request) {
	var req correctRequest
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	corr, err := s.svc.Correct(r.PathValue("id"), req.NewStart, req.NewEnd, req.Reason)
	if err != nil {
		writeErr(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, corr)
}

func (s *Server) resegment(w http.ResponseWriter, r *http.Request) {
	var req resegmentRequest
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	st, err := s.svc.Resegment(req.From, req.To)
	if err != nil {
		writeErr(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) replay(w http.ResponseWriter, r *http.Request) {
	var req replayRequest
	if err := decode(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	replayed, err := s.svc.Replay(req.BlockID)
	if err != nil {
		writeErr(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"replayed": replayed})
}

func statusFor(err error) int {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, store.ErrConfirmed):
		return http.StatusConflict
	case errors.Is(err, store.ErrInvalidBoundary):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}
