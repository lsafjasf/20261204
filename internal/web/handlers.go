package web

import (
	"errors"
	"net/http"
	"os"
	"time"

	"searchfault/internal/faults"
)

func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	faultIDs, err := s.store.ListEvidence(r.Context())
	if err != nil {
		s.renderError(w, http.StatusInternalServerError, "故障列表读取失败", err)
		return
	}
	indexName, tenant := s.config.Defaults()
	page := homePageData(s.config, faultIDs, indexName, tenant)
	s.render(w, http.StatusOK, "home.html", page)
}

func (s *Server) handleFaultPage(w http.ResponseWriter, r *http.Request) {
	faultID := r.PathValue("id")
	evidence, err := s.store.LoadEvidence(r.Context(), faultID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.renderError(w, http.StatusNotFound, "故障记录不存在", err)
			return
		}
		s.renderError(w, http.StatusInternalServerError, "故障证据读取失败", err)
		return
	}
	comparisons, err := s.store.LoadComparisons(r.Context(), faultID)
	if err != nil {
		s.renderError(w, http.StatusInternalServerError, "修复对照读取失败", err)
		return
	}
	page, err := s.faultPageData(evidence, comparisons)
	if err != nil {
		s.renderError(w, http.StatusInternalServerError, "故障页构建失败", err)
		return
	}
	s.render(w, http.StatusOK, "fault.html", page)
}

func (s *Server) handleFaultAPI(w http.ResponseWriter, r *http.Request) {
	faultID := r.PathValue("id")
	evidence, err := s.store.LoadEvidence(r.Context(), faultID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSONError(w, http.StatusNotFound, errors.New("fault not found"))
			return
		}
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, sanitizeEvidence(evidence))
}

func (s *Server) handleComparisonsAPI(w http.ResponseWriter, r *http.Request) {
	_, err := s.store.LoadEvidence(r.Context(), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSONError(w, http.StatusNotFound, errors.New("fault not found"))
			return
		}
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	bundle, err := s.store.LoadComparisons(r.Context(), r.PathValue("id"))
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, bundle)
}

func (s *Server) handleFaultListAPI(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListEvidence(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err)
		return
	}
	type item struct {
		FaultID       string                `json:"fault_id"`
		Status        faults.EvidenceStatus `json:"status"`
		CreatedAt     string                `json:"created_at"`
		UpdatedAt     string                `json:"updated_at"`
		Attempts      int                   `json:"attempts"`
		FailureKind   faults.FailureKind    `json:"failure_kind"`
		FailureStage  faults.StageName      `json:"failure_stage"`
		EvidenceURL   string                `json:"evidence_url"`
		ComparisonURL string                `json:"comparison_url"`
	}
	out := make([]item, 0, len(items))
	for _, evidence := range items {
		entry := item{
			FaultID:       evidence.FaultID,
			Status:        evidence.Status,
			CreatedAt:     evidence.CreatedAt.Format(time.RFC3339),
			UpdatedAt:     evidence.UpdatedAt.Format(time.RFC3339),
			Attempts:      len(evidence.Attempts),
			EvidenceURL:   "/api/faults/" + evidence.FaultID,
			ComparisonURL: "/api/faults/" + evidence.FaultID + "/comparisons",
		}
		if failure := evidence.FirstFailure(); failure != nil && failure.Failure != nil {
			entry.FailureKind = failure.Failure.Kind
			entry.FailureStage = failure.Failure.Stage
		}
		out = append(out, entry)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"faults": out,
		"count":  len(out),
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":            "ok",
		"data_root":         s.store.Root(),
		"timing_source":     s.config.Sources.Timings,
		"suggestion_source": s.config.Sources.Suggestions,
	})
}

func (s *Server) render(w http.ResponseWriter, status int, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := s.templates.ExecuteTemplate(w, name, data); err != nil {
		s.logger.Error("render template", "template", name, "error", err)
	}
}

func (s *Server) renderError(w http.ResponseWriter, status int, title string, err error) {
	s.render(w, status, "error.html", errorPageData{
		Status:  status,
		Title:   title,
		Message: err.Error(),
	})
}

func sanitizeEvidence(evidence *faults.Evidence) *faults.Evidence {
	if evidence == nil {
		return nil
	}
	copy := *evidence
	copy.Attempts = make([]faults.Attempt, len(evidence.Attempts))
	for index, attempt := range evidence.Attempts {
		copy.Attempts[index] = sanitizeAttempt(attempt)
	}
	return &copy
}
