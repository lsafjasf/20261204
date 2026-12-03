package httpapi

import (
	"net/http"
	"time"

	"takeover/internal/control"
	"takeover/internal/domain"
)

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	actor, err := principalFromHeaders(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	session, err := s.svc.CreateSession(actor)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, session)
}

func (s *Server) listSessions(w http.ResponseWriter, _ *http.Request) {
	sessions, err := s.svc.ListSessions()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
}

func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	session, err := s.svc.GetSession(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, session)
}

func (s *Server) getContext(w http.ResponseWriter, r *http.Request) {
	actor, err := principalFromHeaders(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	ctx, err := s.svc.HandoverContext(actor, r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ctx)
}

func (s *Server) currentPlan(w http.ResponseWriter, r *http.Request) {
	actor, err := principalFromHeaders(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	plan, err := s.svc.CurrentPlan(actor)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

type reasonRequest struct {
	Reason string `json:"reason"`
}

func (s *Server) takeover(w http.ResponseWriter, r *http.Request) {
	actor, err := principalFromHeaders(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	var req reasonRequest
	if r.ContentLength != 0 {
		if err := decode(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
			return
		}
	}
	ctx, record, err := s.svc.Takeover(actor, r.PathValue("id"), req.Reason)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"context": ctx, "handover": record})
}

func (s *Server) returnControl(w http.ResponseWriter, r *http.Request) {
	actor, err := principalFromHeaders(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	var req reasonRequest
	if r.ContentLength != 0 {
		if err := decode(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
			return
		}
	}
	report, record, err := s.svc.ReturnControl(actor, r.PathValue("id"), req.Reason)
	if err != nil {
		if err == domain.ErrRevalidationFailed {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":    err.Error(),
				"report":   report,
				"handover": record,
			})
			return
		}
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"report": report, "handover": record})
}

func (s *Server) decideApproval(w http.ResponseWriter, r *http.Request) {
	actor, err := principalFromHeaders(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	var req struct {
		Approve bool   `json:"approve"`
		Comment string `json:"comment"`
	}
	if err := decode(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
		return
	}
	step, err := s.svc.DecideApproval(actor, r.PathValue("id"), req.Approve, req.Comment)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, step)
}

func (s *Server) searchHandovers(w http.ResponseWriter, r *http.Request) {
	actor, err := principalFromHeaders(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	q := control.HandoverQuery{
		SessionID: r.URL.Query().Get("sessionId"),
		ActorID:   r.URL.Query().Get("actorId"),
		Text:      r.URL.Query().Get("q"),
	}
	if kind := r.URL.Query().Get("kind"); kind != "" {
		q.Kind = domain.HandoverKind(kind)
	}
	if from := r.URL.Query().Get("from"); from != "" {
		if t, perr := time.Parse(time.RFC3339, from); perr == nil {
			q.From = t
		}
	}
	if to := r.URL.Query().Get("to"); to != "" {
		if t, perr := time.Parse(time.RFC3339, to); perr == nil {
			q.To = t
		}
	}
	records, err := s.svc.SearchHandovers(actor, q)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"records": records, "count": len(records)})
}
