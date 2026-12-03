package web

import (
	"bytes"
	"net/http"
	"strconv"

	"impacttrace/internal/model"
)

func (s *Server) indexPage(w http.ResponseWriter, r *http.Request) {
	state := s.svc.Snapshot()
	s.renderTemplate(w, http.StatusOK, "index.html", makeIndexData(state))
}

func (s *Server) answerPage(w http.ResponseWriter, r *http.Request) {
	state := s.svc.Snapshot()
	answer, ok := findAnswer(state, r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	created := r.URL.Query().Get("created") == "1"
	s.renderTemplate(w, http.StatusOK, "answer.html", makeAnswerData(state, answer, created))
}

func (s *Server) regeneratePage(w http.ResponseWriter, r *http.Request) {
	answer, err := s.svc.Answer(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	state := s.svc.Snapshot()
	s.renderTemplate(w, http.StatusOK, "regenerate.html", makeAnswerData(state, answer, false))
}

func (s *Server) regenerateAnswer(w http.ResponseWriter, r *http.Request) {
	draft, err := s.svc.RegenerateAnswer(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	http.Redirect(w, r, "/answers/"+draft.ID+"?created=1", http.StatusSeeOther)
}

func (s *Server) cleanupPage(w http.ResponseWriter, r *http.Request) {
	state := s.svc.Snapshot()
	s.renderTemplate(w, http.StatusOK, "cleanup.html", makeCleanupData(state))
}

func (s *Server) cleanupStartPage(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "无法解析表单", http.StatusBadRequest)
		return
	}
	_, err := s.svc.StartCleanup(formInt(r, "batch_size", 3))
	if err != nil {
		writeError(w, err)
		return
	}
	http.Redirect(w, r, "/cleanup", http.StatusSeeOther)
}

func (s *Server) cleanupResumePage(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "无法解析表单", http.StatusBadRequest)
		return
	}
	_, err := s.svc.ResumeCleanup(r.PathValue("id"), formInt(r, "batch_size", 3))
	if err != nil {
		writeError(w, err)
		return
	}
	http.Redirect(w, r, "/cleanup", http.StatusSeeOther)
}

func (s *Server) cleanupRestorePage(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "无法解析表单", http.StatusBadRequest)
		return
	}
	_, err := s.svc.RestoreCleanup(r.PathValue("id"), formInt(r, "batch_size", 3))
	if err != nil {
		writeError(w, err)
		return
	}
	http.Redirect(w, r, "/cleanup", http.StatusSeeOther)
}

func (s *Server) startQueryPage(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "无法解析表单", http.StatusBadRequest)
		return
	}
	_, err := s.svc.StartQuery(
		r.FormValue("text"),
		splitList(r.FormValue("cache_keys")),
		splitList(r.FormValue("citation_ids")),
		splitList(r.FormValue("document_ids")),
	)
	if err != nil {
		writeError(w, err)
		return
	}
	http.Redirect(w, r, "/cleanup", http.StatusSeeOther)
}

func (s *Server) finishQueryPage(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.FinishQuery(r.PathValue("id")); err != nil {
		writeError(w, err)
		return
	}
	http.Redirect(w, r, "/cleanup", http.StatusSeeOther)
}

func (s *Server) renderTemplate(w http.ResponseWriter, status int, name string, data any) {
	var buf bytes.Buffer
	if err := s.templates.ExecuteTemplate(&buf, name, data); err != nil {
		http.Error(w, "渲染页面失败", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

func findAnswer(state model.State, id string) (model.Answer, bool) {
	for _, answer := range state.Answers {
		if answer.ID == id {
			return answer, true
		}
	}
	return model.Answer{}, false
}

func formInt(r *http.Request, name string, fallback int) int {
	value := r.FormValue(name)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}
