package web

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"impacttrace/internal/app"
)

func (s *Server) apiState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.Snapshot())
}

func (s *Server) apiAnswer(w http.ResponseWriter, r *http.Request) {
	answer, err := s.svc.Answer(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	state := s.svc.Snapshot()
	writeJSON(w, http.StatusOK, makeAnswerData(state, answer, false))
}

func (s *Server) apiDeleteDocument(w http.ResponseWriter, r *http.Request) {
	report, err := s.svc.DeleteDocument(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "document deleted",
		"impact": report,
	})
}

func (s *Server) apiReplaceDocument(w http.ResponseWriter, r *http.Request) {
	title, content, err := readReplaceRequest(w, r)
	if err != nil {
		writeError(w, err)
		return
	}
	report, err := s.svc.ReplaceDocument(r.PathValue("id"), title, content)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "document replaced",
		"impact": report,
	})
}

func (s *Server) apiRegenerateAnswer(w http.ResponseWriter, r *http.Request) {
	draft, err := s.svc.RegenerateAnswer(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, draft)
}

func (s *Server) apiStartQuery(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text        string   `json:"text"`
		CacheKeys   []string `json:"cache_keys"`
		CitationIDs []string `json:"citation_ids"`
		DocumentIDs []string `json:"document_ids"`
	}
	if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		if err := readOptionalJSON(w, r, &req); err != nil {
			writeError(w, err)
			return
		}
	} else {
		_ = r.ParseForm()
		req.Text = r.FormValue("text")
		req.CacheKeys = splitList(r.FormValue("cache_keys"))
		req.CitationIDs = splitList(r.FormValue("citation_ids"))
		req.DocumentIDs = splitList(r.FormValue("document_ids"))
	}
	query, err := s.svc.StartQuery(req.Text, req.CacheKeys, req.CitationIDs, req.DocumentIDs)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, query)
}

func (s *Server) apiFinishQuery(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.FinishQuery(r.PathValue("id")); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "query finished"})
}

func (s *Server) apiStartCleanup(w http.ResponseWriter, r *http.Request) {
	batchSize, err := readBatchSize(w, r, 3)
	if err != nil {
		writeError(w, err)
		return
	}
	outcome, err := s.svc.StartCleanup(batchSize)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, outcome)
}

func (s *Server) apiResumeCleanup(w http.ResponseWriter, r *http.Request) {
	batchSize, err := readBatchSize(w, r, 3)
	if err != nil {
		writeError(w, err)
		return
	}
	outcome, err := s.svc.ResumeCleanup(r.PathValue("id"), batchSize)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, outcome)
}

func (s *Server) apiRestoreCleanup(w http.ResponseWriter, r *http.Request) {
	batchSize, err := readBatchSize(w, r, 3)
	if err != nil {
		writeError(w, err)
		return
	}
	outcome, err := s.svc.RestoreCleanup(r.PathValue("id"), batchSize)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, outcome)
}

func readReplaceRequest(w http.ResponseWriter, r *http.Request) (string, string, error) {
	if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		var req struct {
			Title   string `json:"title"`
			Content string `json:"content"`
			Body    string `json:"body"`
			Text    string `json:"text"`
		}
		if err := readOptionalJSON(w, r, &req); err != nil {
			return "", "", err
		}
		content := req.Content
		if content == "" {
			content = req.Body
		}
		if content == "" {
			content = req.Text
		}
		return req.Title, content, nil
	}
	if err := r.ParseForm(); err != nil {
		return "", "", err
	}
	content := r.FormValue("content")
	if content == "" {
		content = r.FormValue("body")
	}
	return r.FormValue("title"), content, nil
}

func readBatchSize(w http.ResponseWriter, r *http.Request, fallback int) (int, error) {
	if value := r.URL.Query().Get("batch_size"); value != "" {
		return parseBatchSize(value, fallback)
	}
	if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		var req struct {
			BatchSize int `json:"batch_size"`
		}
		if err := readOptionalJSON(w, r, &req); err != nil {
			return 0, err
		}
		if req.BatchSize > 0 {
			return req.BatchSize, nil
		}
		return fallback, nil
	}
	if err := r.ParseForm(); err != nil {
		return 0, err
	}
	return formInt(r, "batch_size", fallback), nil
}

func readOptionalJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	err := json.NewDecoder(r.Body).Decode(dst)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err != nil {
		return app.ErrInvalidInput
	}
	return nil
}

func parseBatchSize(value string, fallback int) (int, error) {
	size, err := strconv.Atoi(value)
	if err != nil {
		return 0, app.ErrInvalidInput
	}
	if size <= 0 {
		return fallback, nil
	}
	return size, nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	message := "内部错误"
	if errors.Is(err, app.ErrNotFound) {
		status = http.StatusNotFound
		message = err.Error()
	} else if errors.Is(err, app.ErrInvalidInput) {
		status = http.StatusBadRequest
		message = err.Error()
	}
	writeJSON(w, status, map[string]string{"error": message})
}
