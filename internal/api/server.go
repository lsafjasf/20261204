// Package api exposes the migration orchestration over HTTP using only the
// Go standard library net/http mux (Go 1.22+ method patterns). It also
// serves the single-page migration console; the page is a static asset
// embedded into the binary and all of its data comes from the JSON API.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"

	"embedding-migration/internal/index"
	"embedding-migration/internal/migrate"
)

// Server holds HTTP dependencies.
type Server struct {
	svc      Service
	log      *slog.Logger
	pageHTML []byte
}

// New creates an API server. pageHTML is the embedded migration console.
func New(svc Service, pageHTML []byte, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	return &Server{svc: svc, log: log, pageHTML: pageHTML}
}

// Handler builds the routed HTTP handler with logging and panic recovery.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/models", s.handleModels)
	mux.HandleFunc("GET /api/corpus", s.handleCorpus)
	mux.HandleFunc("GET /api/versions", s.handleVersions)
	mux.HandleFunc("GET /api/mapping", s.handleMapping)
	mux.HandleFunc("GET /api/migration/state", s.handleState)
	mux.HandleFunc("POST /api/migration/compare", s.handleCompare)
	mux.HandleFunc("POST /api/migration/recall", s.handleRecall)
	mux.HandleFunc("GET /api/migration/recall/latest", s.handleLatestReport)
	mux.HandleFunc("POST /api/migration/rebuild", s.handleRebuild)
	mux.HandleFunc("POST /api/versions/activate", s.handleActivate)
	mux.HandleFunc("POST /api/search", s.handleSearchPost)
	mux.HandleFunc("GET /api/search", s.handleSearchGet)
	mux.HandleFunc("GET /", s.handlePage)

	return s.recoverMiddleware(s.loggingMiddleware(mux))
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":       "ok",
		"service":      "embedding-migration",
		"go_version":   runtime.Version(),
		"time":         time.Now().UTC(),
		"mapping_path": s.svc.MappingPath(),
		"versions":     s.svc.Registry().IDs(),
	})
}

func (s *Server) handleModels(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"profiles": s.svc.ModelProfiles(),
		"versions": s.svc.Registry().List(),
	})
}

func (s *Server) handleCorpus(w http.ResponseWriter, _ *http.Request) {
	c := s.svc.Corpus()
	writeJSON(w, http.StatusOK, map[string]any{
		"topics":      c.Topics,
		"documents":   c.Documents,
		"queries":     c.Queries,
		"doc_count":   len(c.Documents),
		"query_count": len(c.Queries),
		"topic_count": len(c.Topics),
	})
}

func (s *Server) handleVersions(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"active_version": s.svc.State().ActiveVersion,
		"versions":       s.svc.Registry().List(),
	})
}

func (s *Server) handleMapping(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.Mapping())
}

func (s *Server) handleState(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.State())
}

func (s *Server) handleCompare(w http.ResponseWriter, r *http.Request) {
	res, err := s.svc.Compare(r.Context())
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	s.log.Info("migration compare completed", "old_dim", res.Old.Dim, "new_dim", res.New.Dim)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRecall(w http.ResponseWriter, r *http.Request) {
	rep, err := s.svc.RunRecall(r.Context())
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	s.log.Info("recall comparison completed", "gate_pass", rep.Gate.Pass,
		"old", rep.Gate.OldRecall, "new", rep.Gate.NewRecall)
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleLatestReport(w http.ResponseWriter, _ *http.Request) {
	rep := s.svc.LastReport()
	if rep == nil {
		writeError(w, http.StatusNotFound, "no_recall_report",
			"尚未执行召回对照，请先调用 POST /api/migration/recall")
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleRebuild(w http.ResponseWriter, r *http.Request) {
	res, err := s.svc.Rebuild(r.Context())
	if err != nil {
		var gateErr *migrate.GateFailedError
		if errors.As(err, &gateErr) {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":  map[string]any{"code": "gate_failed", "message": err.Error()},
				"report": gateErr.Report,
			})
			return
		}
		s.writeServiceError(w, err)
		return
	}
	s.log.Info("index rebuilt and promoted", "promoted", res.Promoted, "active", res.ActiveVersion)
	writeJSON(w, http.StatusOK, res)
}

type activateRequest struct {
	Version string `json:"version"`
}

func (s *Server) handleActivate(w http.ResponseWriter, r *http.Request) {
	var req activateRequest
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, context.Canceled) {
			writeError(w, http.StatusBadRequest, "invalid_json", "请求体不是合法 JSON")
			return
		}
	}
	st, err := s.svc.Activate(r.Context(), req.Version)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

type searchRequest struct {
	Version string `json:"version"`
	Query   string `json:"query"`
	K       int    `json:"k"`
}

func (s *Server) handleSearchPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req searchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求体不是合法 JSON")
		return
	}
	s.doSearch(w, r, req.Version, req.Query, req.K)
}

func (s *Server) handleSearchGet(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := q.Get("q")
	if query == "" {
		query = q.Get("query")
	}
	k, _ := strconv.Atoi(q.Get("k"))
	s.doSearch(w, r, q.Get("version"), query, k)
}

func (s *Server) doSearch(w http.ResponseWriter, r *http.Request, version, query string, k int) {
	res, err := s.svc.Search(r.Context(), version, query, k)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" && r.URL.Path != "/index.html" {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeError(w, http.StatusNotFound, "not_found", "接口不存在: "+r.URL.Path)
			return
		}
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(s.pageHTML)
}

func (s *Server) writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, migrate.ErrVersionRequired), errors.Is(err, migrate.ErrQueryRequired):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, index.ErrVersionNotFound):
		writeError(w, http.StatusNotFound, "version_not_found", err.Error())
	default:
		s.log.Error("api handler failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "服务内部错误，请查看日志")
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{"code": code, "message": message},
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (s *Server) loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.log.Info("http", "method", r.Method, "path", r.URL.Path,
			"status", rec.status, "duration_ms", time.Since(start).Milliseconds())
	})
}

func (s *Server) recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.log.Error("panic recovered", "panic", rec, "path", r.URL.Path)
				writeError(w, http.StatusInternalServerError, "panic", "服务器内部错误")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
