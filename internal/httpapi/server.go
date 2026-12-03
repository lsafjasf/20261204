// Package httpapi exposes the license-audit workflow over JSON HTTP and
// serves the embedded single-page console.
package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"time"

	"github.com/lsafjasf/20261204/licenseaudit/internal/audit"
	"github.com/lsafjasf/20261204/licenseaudit/internal/model"
	"github.com/lsafjasf/20261204/licenseaudit/internal/store"
)

// Server wires the audit service, store and embedded web console.
type Server struct {
	svc     *audit.Service
	st      *store.Store
	web     http.Handler
	mockURL string
}

// New builds the HTTP handler. webFS is the embedded web directory.
func New(svc *audit.Service, st *store.Store, webFS fs.FS, mockURL string) http.Handler {
	sub, err := fs.Sub(webFS, ".")
	if err != nil {
		log.Fatalf("web fs: %v", err)
	}
	s := &Server{
		svc:     svc,
		st:      st,
		web:     http.FileServer(http.FS(sub)),
		mockURL: mockURL,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/healthz", s.health)
	mux.HandleFunc("GET /api/meta", s.meta)
	mux.HandleFunc("GET /api/registry", s.registry)
	mux.HandleFunc("GET /api/sources/{id}", s.source)
	mux.HandleFunc("GET /api/sources/{id}/license-page", s.licensePage)
	mux.HandleFunc("POST /api/audit/run", s.runAudit)
	mux.HandleFunc("GET /api/reports/latest", s.latestReport)
	mux.HandleFunc("GET /api/conflicts", s.listConflicts)
	mux.HandleFunc("POST /api/conflicts/{id}/resolve", s.resolveConflict)
	mux.HandleFunc("POST /api/conflicts/resolve-all", s.resolveAll)
	mux.HandleFunc("GET /api/exports", s.listExports)
	mux.HandleFunc("POST /api/exports", s.createExport)
	mux.HandleFunc("GET /api/exports/{id}/download", s.downloadExport)
	mux.Handle("GET /", s.web)
	return requestLog(recoverer(mux))
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"service": "knowledge-license-audit", "status": "ok",
		"go": "go1.24-stdlib", "at": time.Now().UTC(), "mock_url": s.mockURL,
	})
}

func (s *Server) meta(w http.ResponseWriter, _ *http.Request) {
	uses := make([]map[string]string, 0, len(model.AllUses))
	for _, u := range model.AllUses {
		uses = append(uses, map[string]string{"code": string(u), "label": model.UseLabel(u)})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"uses":                uses,
		"violation_kinds":     []map[string]string{{"code": string(model.ViolationUse), "label": model.ViolationLabel(model.ViolationUse)}, {"code": string(model.ViolationRegion), "label": model.ViolationLabel(model.ViolationRegion)}, {"code": string(model.ViolationExpired), "label": model.ViolationLabel(model.ViolationExpired)}, {"code": string(model.ViolationNotEffective), "label": model.ViolationLabel(model.ViolationNotEffective)}, {"code": string(model.ViolationWindowBad), "label": model.ViolationLabel(model.ViolationWindowBad)}, {"code": string(model.ViolationPageMissing), "label": model.ViolationLabel(model.ViolationPageMissing)}},
		"conflict_statuses":   []map[string]string{{"code": string(model.ConflictOpen), "label": model.ConflictStatusLabel(model.ConflictOpen)}, {"code": string(model.ConflictResolved), "label": model.ConflictStatusLabel(model.ConflictResolved)}, {"code": string(model.ConflictBlocked), "label": model.ConflictStatusLabel(model.ConflictBlocked)}, {"code": string(model.ConflictClosed), "label": model.ConflictStatusLabel(model.ConflictClosed)}},
		"processing_statuses": []map[string]string{{"code": string(model.ProcPending), "label": model.ProcessingLabel(model.ProcPending)}, {"code": string(model.ProcMockSuggested), "label": model.ProcessingLabel(model.ProcMockSuggested)}, {"code": string(model.ProcReplaced), "label": model.ProcessingLabel(model.ProcReplaced)}, {"code": string(model.ProcUnusable), "label": model.ProcessingLabel(model.ProcUnusable)}, {"code": string(model.ProcClosed), "label": model.ProcessingLabel(model.ProcClosed)}},
	})
}

func (s *Server) registry(w http.ResponseWriter, _ *http.Request) {
	reg, err := s.st.LoadRegistry()
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, reg)
}

func (s *Server) source(w http.ResponseWriter, r *http.Request) {
	reg, err := s.st.LoadRegistry()
	if err != nil {
		writeServiceError(w, err)
		return
	}
	src, ok := reg.Source(r.PathValue("id"))
	if !ok {
		writeAPIError(w, http.StatusNotFound, fmt.Sprintf("来源 %s 不存在", r.PathValue("id")))
		return
	}
	writeJSON(w, http.StatusOK, src)
}

func (s *Server) licensePage(w http.ResponseWriter, r *http.Request) {
	page, err := s.svc.FetchLicensePage(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) latestReport(w http.ResponseWriter, _ *http.Request) {
	report := s.svc.LastReport()
	if report == nil {
		writeAPIError(w, http.StatusNotFound, "尚未运行审计，请先执行 POST /api/audit/run")
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) listConflicts(w http.ResponseWriter, _ *http.Request) {
	ledger, err := s.svc.ListConflicts()
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ledger)
}

func (s *Server) listExports(w http.ResponseWriter, _ *http.Request) {
	ledger, err := s.svc.ListExports()
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ledger)
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(value); err != nil {
		log.Printf("encode response: %v", err)
	}
}

func writeAPIError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeAPIError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, store.ErrValidation):
		writeAPIError(w, http.StatusUnprocessableEntity, err.Error())
	default:
		log.Printf("api error: %v", err)
		writeAPIError(w, http.StatusInternalServerError, "服务处理失败，请查看日志或重试")
	}
}

func decodeBody(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(target); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return fmt.Errorf("请求 JSON 无效: %w", err)
	}
	return nil
}

func requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
	})
}

func recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic serving %s %s: %v", r.Method, r.URL.Path, rec)
				writeAPIError(w, http.StatusInternalServerError, "服务内部错误")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
