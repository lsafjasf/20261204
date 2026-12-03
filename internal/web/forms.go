package web

import (
	"net/http"
	"net/url"

	"attachrevoke/internal/revoke"
)

// formRevoke 处理引用页上的“撤销全部引用”表单，成功后 303 回到引用页。
func (s *Server) formRevoke(w http.ResponseWriter, r *http.Request) {
	attID := r.PathValue("id")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form payload", http.StatusBadRequest)
		return
	}
	_, err := s.svc.RevokeAttachment(attID, revoke.RevokeInput{
		Operator: r.FormValue("operator"),
		Reason:   r.FormValue("reason"),
	})
	if err != nil {
		loc := "/references/" + url.PathEscape(attID) + "?error=" + url.QueryEscape(err.Error())
		http.Redirect(w, r, loc, http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/references/"+url.PathEscape(attID)+"?done=revoked", http.StatusSeeOther)
}

// formReauthorize 处理单条引用的“重新授权”表单；理由由本地 mock 生成。
func (s *Server) formReauthorize(w http.ResponseWriter, r *http.Request) {
	refID := r.PathValue("id")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form payload", http.StatusBadRequest)
		return
	}
	rec, err := s.svc.ReauthorizeReference(refID, revoke.ReauthInput{
		RequestedBy: r.FormValue("requested_by"),
		Hint:        r.FormValue("hint"),
	})
	if err != nil {
		attID := r.FormValue("attachment_id")
		if attID == "" {
			if ref, getErr := s.svc.GetReference(refID); getErr == nil {
				attID = ref.AttachmentID
			}
		}
		loc := "/"
		if attID != "" {
			loc = "/references/" + url.PathEscape(attID)
		}
		http.Redirect(w, r, loc+"?error="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	loc := "/references/" + url.PathEscape(rec.AttachmentID) +
		"?done=reauth&ref=" + url.QueryEscape(rec.ReferenceID)
	http.Redirect(w, r, loc, http.StatusSeeOther)
}

// formFinishTask 处理“结束运行任务并推进延迟清理”表单。
func (s *Server) formFinishTask(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form payload", http.StatusBadRequest)
		return
	}
	attID := r.FormValue("attachment_id")
	if _, err := s.svc.FinishTask(taskID); err != nil {
		loc := "/"
		if attID != "" {
			loc = "/references/" + url.PathEscape(attID)
		}
		http.Redirect(w, r, loc+"?error="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	loc := "/"
	if attID != "" {
		loc = "/references/" + url.PathEscape(attID) + "?done=cleaned"
	} else {
		loc = "/?done=cleaned"
	}
	http.Redirect(w, r, loc, http.StatusSeeOther)
}
