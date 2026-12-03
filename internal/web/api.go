package web

import (
	"encoding/json"
	"errors"
	"net/http"

	"attachrevoke/internal/revoke"
)

func (s *Server) apiListAttachments(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"attachments": s.svc.ListAttachments()})
}

func (s *Server) apiAttachment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	att, err := s.svc.GetAttachment(id)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"attachment":   att,
		"references":   s.svc.ReferenceViews(id),
		"audit_marker": s.svc.LatestMarker(id),
	})
}

// apiContent 是附件内容读取的访问控制入口，?ref=REF-... 携带恢复授权引用。
func (s *Server) apiContent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	content, err := s.svc.ReadAttachment(id, revoke.ReadOptions{
		ViaRefID: r.URL.Query().Get("ref"),
		Caller:   "http:" + r.RemoteAddr,
	})
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, content)
}

func (s *Server) apiReferences(w http.ResponseWriter, r *http.Request) {
	attID := r.URL.Query().Get("attachment_id")
	if attID == "" {
		writeJSON(w, http.StatusOK, map[string]any{"references": s.svc.ListReferences()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"attachment_id": attID,
		"references":    s.svc.ReferenceViews(attID),
	})
}

func (s *Server) apiRevoke(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var input revoke.RevokeInput
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&input)
	}
	result, err := s.svc.RevokeAttachment(id, input)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) apiReauthorize(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var input revoke.ReauthInput
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&input)
	}
	rec, err := s.svc.ReauthorizeReference(id, input)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) apiFinishTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	result, err := s.svc.FinishTask(id)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) apiAudit(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.AuditSnapshot())
}

func (s *Server) apiPendingCleanups(w http.ResponseWriter, _ *http.Request) {
	doc := s.svc.AuditSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{"pending_cleanups": doc.PendingCleanups})
}

func (s *Server) apiEvidence(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"events": s.svc.EvidenceEvents(),
	})
}

func (s *Server) apiEvidenceVerify(w http.ResponseWriter, _ *http.Request) {
	err := s.svc.VerifyEvidence()
	if err != nil {
		if errors.Is(err, revoke.ErrChainTampered) {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		s.writeServiceError(w, err)
		return
	}
	count, head := chainHeadOf(s.svc.EvidenceEvents())
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "events": count, "head_hash": head})
}

func chainHeadOf(events []revoke.Event) (int, string) {
	if len(events) == 0 {
		return 0, revoke.ChainGenesis
	}
	return len(events), events[len(events)-1].Hash
}
