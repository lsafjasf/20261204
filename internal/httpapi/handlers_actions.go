package httpapi

import (
	"net/http"

	"takeover/internal/control"
	"takeover/internal/domain"
)

func (s *Server) recordAction(w http.ResponseWriter, r *http.Request) {
	actor, err := principalFromHeaders(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	var req struct {
		Name    string              `json:"name"`
		Summary string              `json:"summary"`
		Status  domain.ActionStatus `json:"status"`
		Reason  string              `json:"reason"`
		Detail  string              `json:"detail"`
	}
	if err := decode(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
		return
	}
	action, err := s.svc.RecordAction(actor, r.PathValue("id"), control.RecordActionInput{
		Name:    req.Name,
		Summary: req.Summary,
		Status:  req.Status,
		Reason:  req.Reason,
		Detail:  req.Detail,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, action)
}

func (s *Server) recordFailure(w http.ResponseWriter, r *http.Request) {
	actor, err := principalFromHeaders(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	var req struct {
		Reason string `json:"reason"`
		Detail string `json:"detail"`
	}
	if err := decode(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
		return
	}
	failure, err := s.svc.RecordFailure(actor, r.PathValue("id"), req.Reason, req.Detail)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, failure)
}

func (s *Server) executeSideEffect(w http.ResponseWriter, r *http.Request) {
	actor, err := principalFromHeaders(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	var req struct {
		Name    string `json:"name"`
		Summary string `json:"summary"`
	}
	if err := decode(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
		return
	}
	result, err := s.svc.ExecuteSideEffect(actor, r.PathValue("id"), req.Name, req.Summary)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusOK
	if !result.Allowed {
		status = http.StatusConflict
	}
	writeJSON(w, status, result)
}
