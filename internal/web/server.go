package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"searchfault/internal/engine"
	"searchfault/internal/faults"
	"searchfault/internal/idgen"
	"searchfault/internal/mockdata"
	"searchfault/internal/store"
)

//go:embed templates/*.html
var templateFiles embed.FS

type Server struct {
	config    *mockdata.Config
	engine    *engine.Engine
	store     *store.Store
	logger    *slog.Logger
	templates *template.Template
	repairMu  sync.Mutex
	now       func() time.Time
}

func New(config *mockdata.Config, engine *engine.Engine, storage *store.Store, logger *slog.Logger) (*Server, error) {
	templates, err := template.ParseFS(templateFiles, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("parse templates: %w", err)
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{
		config:    config,
		engine:    engine,
		store:     storage,
		logger:    logger,
		templates: templates,
		now:       func() time.Time { return time.Now().UTC() },
	}, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.handleHome)
	mux.HandleFunc("POST /search", s.handleSearchForm)
	mux.HandleFunc("POST /api/searches", s.handleSearchAPI)
	mux.HandleFunc("GET /api/faults", s.handleFaultListAPI)
	mux.HandleFunc("GET /faults/{id}", s.handleFaultPage)
	mux.HandleFunc("GET /api/faults/{id}", s.handleFaultAPI)
	mux.HandleFunc("GET /api/faults/{id}/comparisons", s.handleComparisonsAPI)
	mux.HandleFunc("POST /api/faults/{id}/repairs", s.handleRepairAPI)
	mux.HandleFunc("POST /faults/{id}/repair", s.handleRepairForm)
	mux.HandleFunc("GET /healthz", s.handleHealth)
	return s.securityHeaders(mux)
}

type searchAPIResponse struct {
	FaultID       string         `json:"fault_id,omitempty"`
	Attempt       faults.Attempt `json:"attempt"`
	EvidenceURL   string         `json:"evidence_url,omitempty"`
	ComparisonURL string         `json:"comparison_url,omitempty"`
}

func (s *Server) handleSearchAPI(w http.ResponseWriter, r *http.Request) {
	var request faults.SearchRequest
	if err := decodeJSONBody(w, r, &request, false); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	attempt, err := s.engine.Search(request)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	response := searchAPIResponse{Attempt: sanitizeAttempt(attempt)}
	if attempt.Failure != nil {
		faultID, err := s.persistFailure(r.Context(), attempt)
		if err != nil {
			s.logger.Error("persist failure evidence", "error", err)
			writeJSONError(w, http.StatusInternalServerError, err)
			return
		}
		response.FaultID = faultID
		response.EvidenceURL = "/api/faults/" + faultID
		writeJSON(w, http.StatusCreated, response)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) handleSearchForm(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.renderError(w, http.StatusBadRequest, "表单解析失败", err)
		return
	}
	request := faults.SearchRequest{
		Query:      r.FormValue("query"),
		Index:      r.FormValue("index"),
		Tenant:     r.FormValue("tenant"),
		RerankMode: r.FormValue("rerank_mode"),
	}
	attempt, err := s.engine.Search(request)
	if err != nil {
		s.renderError(w, http.StatusBadRequest, "检索参数无效", err)
		return
	}
	if attempt.Failure != nil {
		faultID, err := s.persistFailure(r.Context(), attempt)
		if err != nil {
			s.renderError(w, http.StatusInternalServerError, "失败证据保存失败", err)
			return
		}
		http.Redirect(w, r, "/faults/"+faultID, http.StatusSeeOther)
		return
	}
	page := searchSuccessPageData(attempt)
	s.render(w, http.StatusOK, "success.html", page)
}

func (s *Server) handleRepairAPI(w http.ResponseWriter, r *http.Request) {
	var overrides faults.SearchRequest
	if err := decodeJSONBody(w, r, &overrides, true); err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	faultID := r.PathValue("id")
	updated, attempt, comparison, err := s.repair(r.Context(), faultID, overrides)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, errNoRepairableAttempt) {
			status = http.StatusConflict
		} else if errors.Is(err, errNotFound) {
			status = http.StatusNotFound
		}
		writeJSONError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"fault_id":       faultID,
		"status":         updated.Status,
		"attempt":        sanitizeAttempt(attempt),
		"comparison":     comparison,
		"evidence_url":   "/api/faults/" + faultID,
		"comparison_url": "/api/faults/" + faultID + "/comparisons",
	})
}

func (s *Server) handleRepairForm(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.renderError(w, http.StatusBadRequest, "修复表单解析失败", err)
		return
	}
	overrides := faults.SearchRequest{
		Query:      r.FormValue("query"),
		Index:      r.FormValue("index"),
		Tenant:     r.FormValue("tenant"),
		RerankMode: r.FormValue("rerank_mode"),
	}
	faultID := r.PathValue("id")
	_, _, _, err := s.repair(r.Context(), faultID, overrides)
	if err != nil {
		s.renderError(w, http.StatusInternalServerError, "修复失败", err)
		return
	}
	http.Redirect(w, r, "/faults/"+faultID, http.StatusSeeOther)
}

var (
	errNotFound            = errors.New("fault not found")
	errNoRepairableAttempt = errors.New("latest attempt is not a failure")
)

func (s *Server) repair(ctx context.Context, faultID string, overrides faults.SearchRequest) (*faults.Evidence, faults.Attempt, faults.Comparison, error) {
	s.repairMu.Lock()
	defer s.repairMu.Unlock()

	evidence, err := s.store.LoadEvidence(ctx, faultID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, faults.Attempt{}, faults.Comparison{}, errNotFound
		}
		return nil, faults.Attempt{}, faults.Comparison{}, fmt.Errorf("load fault %s: %w", faultID, err)
	}
	latest := evidence.LatestAttempt()
	if latest == nil || latest.Failure == nil {
		return nil, faults.Attempt{}, faults.Comparison{}, errNoRepairableAttempt
	}
	attempt, err := s.engine.Repair(latest, overrides)
	if err != nil {
		return nil, faults.Attempt{}, faults.Comparison{}, err
	}
	now := s.now()
	attempt.Sequence = len(evidence.Attempts) + 1
	evidence.Attempts = append(evidence.Attempts, attempt)
	evidence.UpdatedAt = now
	evidence.LatestRequest = attempt.Request
	if attempt.Outcome == faults.OutcomeSuccess {
		evidence.Status = faults.EvidenceRepaired
	} else {
		evidence.Status = faults.EvidenceRepairFailed
	}
	comparison := faults.BuildComparison(faultID, latest, &attempt)
	comparison.ComparisonID = idgen.New("CMP")
	if err := s.store.SaveEvidence(ctx, evidence); err != nil {
		return nil, faults.Attempt{}, faults.Comparison{}, fmt.Errorf("save repaired evidence: %w", err)
	}
	if err := s.store.AppendComparison(ctx, comparison); err != nil {
		return nil, faults.Attempt{}, faults.Comparison{}, fmt.Errorf("save repair comparison: %w", err)
	}
	return evidence, attempt, comparison, nil
}

func (s *Server) persistFailure(ctx context.Context, attempt faults.Attempt) (string, error) {
	faultID := idgen.New("FLT")
	now := s.now()
	evidence := &faults.Evidence{
		SchemaVersion:   faults.SchemaVersion,
		FaultID:         faultID,
		CreatedAt:       now,
		UpdatedAt:       now,
		Status:          faults.EvidenceOpen,
		OriginalRequest: attempt.Request,
		LatestRequest:   attempt.Request,
		Attempts:        []faults.Attempt{attempt},
	}
	if err := s.store.SaveEvidence(ctx, evidence); err != nil {
		return "", err
	}
	return faultID, nil
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, into any, allowEmpty bool) error {
	const maxBody = 1 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return fmt.Errorf("read request body: %w", err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		if allowEmpty {
			return nil
		}
		return errors.New("request body is required")
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		return fmt.Errorf("decode request body: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("request body must contain one JSON object")
	}
	return nil
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(value)
}

func writeJSONError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]any{
		"error":  err.Error(),
		"status": status,
	})
}

func sanitizeAttempt(attempt faults.Attempt) faults.Attempt {
	attempt.State = nil
	return attempt
}
