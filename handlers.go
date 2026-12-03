package main

import (
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"runtime"
	"time"
)

//go:embed web
var webFS embed.FS

type Server struct {
	svc *Service
	mux *http.ServeMux
}

func NewServer(svc *Service) *Server {
	s := &Server{svc: svc, mux: http.NewServeMux()}
	m := s.mux

	m.HandleFunc("GET /api/health", s.handleHealth)
	m.HandleFunc("GET /api/state", s.handleState)
	m.HandleFunc("GET /api/priorities", s.handlePriorities)
	m.HandleFunc("GET /api/rules", s.handleRules)
	m.HandleFunc("GET /api/rules/{id}", s.handleRule)
	m.HandleFunc("POST /api/rules/{id}", s.handleUpdateRule)
	m.HandleFunc("GET /api/conflicts", s.handleConflicts)
	m.HandleFunc("GET /api/conflicts/{id}", s.handleConflict)
	m.HandleFunc("POST /api/conflicts/{id}/resolve", s.handleResolveConflict)
	m.HandleFunc("POST /api/conflicts/resolve-all", s.handleResolveAll)
	m.HandleFunc("GET /api/samples", s.handleSamples)
	m.HandleFunc("POST /api/samples/validate", s.handleValidateSamples)
	m.HandleFunc("GET /api/versions", s.handleVersions)
	m.HandleFunc("GET /api/versions/{id}", s.handleVersion)
	m.HandleFunc("POST /api/versions/compare", s.handleCompare)
	m.HandleFunc("POST /api/versions/{id}/rollback", s.handleRollback)
	m.HandleFunc("POST /api/publish", s.handlePublish)
	m.HandleFunc("GET /api/persistence", s.handlePersistence)

	webSub, err := fs.Sub(webFS, "web")
	if err != nil {
		log.Fatalf("嵌入静态资源失败: %v", err)
	}
	m.Handle("GET /", http.FileServer(http.FS(webSub)))
	return s
}

func (s *Server) Routes() http.Handler {
	return requestLog(s.mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "service": "prompt-governance",
		"goVersion": runtime.Version(), "stdlibTarget": "go 1.24",
		"dataFile": s.svc.StorePath(), "time": time.Now().UTC(),
	})
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.Snapshot())
}

func (s *Server) handlePriorities(w http.ResponseWriter, r *http.Request) {
	snap := s.svc.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"priorities": snap.Priorities, "validation": snap.PriorityValidation,
		"standard": "Go 1.24 标准库", "chain": priorityChainText(snap.Priorities),
	})
}

func priorityChainText(table PriorityTable) string {
	return PriorityTableText(table)
}

func (s *Server) handleRules(w http.ResponseWriter, r *http.Request) {
	snap := s.svc.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"rules": snap.Rules, "priorities": snap.Priorities,
		"validation": snap.PriorityValidation, "sampleValidation": snap.SampleValidation,
	})
}

func (s *Server) handleRule(w http.ResponseWriter, r *http.Request) {
	rule, ok := s.svc.Rule(r.PathValue("id"))
	if !ok {
		writeAPIError(w, http.StatusNotFound, "RULE_NOT_FOUND", "规则不存在")
		return
	}
	snap := s.svc.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{"rule": rule, "priorities": snap.Priorities})
}

func (s *Server) handleUpdateRule(w http.ResponseWriter, r *http.Request) {
	var req UpdateRuleRequest
	if !decodeBody(w, r, &req) {
		return
	}
	result, err := s.svc.UpdateRule(r.PathValue("id"), req)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleConflicts(w http.ResponseWriter, r *http.Request) {
	conflicts := s.svc.Conflicts(r.URL.Query().Get("status"))
	snap := s.svc.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"source": "json-readback", "dataFile": s.svc.StorePath(),
		"conflicts": conflicts, "validation": snap.PriorityValidation,
		"open": snap.Stats.OpenConflicts, "resolved": snap.Stats.ResolvedConflicts,
	})
}

func (s *Server) handleConflict(w http.ResponseWriter, r *http.Request) {
	conflict, ok := s.svc.Conflict(r.PathValue("id"))
	if !ok {
		writeAPIError(w, http.StatusNotFound, "CONFLICT_NOT_FOUND", "冲突记录不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"source": "json-readback", "dataFile": s.svc.StorePath(), "conflict": conflict,
	})
}

func (s *Server) handleResolveConflict(w http.ResponseWriter, r *http.Request) {
	var req ResolveConflictRequest
	if !decodeBody(w, r, &req) {
		return
	}
	conflict, validation, err := s.svc.ResolveConflict(r.PathValue("id"), req)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"conflict": conflict, "sampleValidation": validation,
		"remainingOpen": s.svc.Snapshot().Stats.OpenConflicts,
	})
}

func (s *Server) handleResolveAll(w http.ResponseWriter, r *http.Request) {
	var req ResolveAllRequest
	if !decodeBody(w, r, &req) {
		return
	}
	result, err := s.svc.ResolveAll(req)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleSamples(w http.ResponseWriter, r *http.Request) {
	snap := s.svc.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"source": SourceLocalMock, "samples": snap.Samples,
		"validation": snap.SampleValidation,
	})
}

func (s *Server) handleValidateSamples(w http.ResponseWriter, r *http.Request) {
	snap := s.svc.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"validation": snap.SampleValidation, "source": SourceLocalMock,
		"openConflicts": snap.Stats.OpenConflicts,
	})
}

func (s *Server) handleVersions(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"versions": s.svc.VersionSummaries(), "publishedVersionId": s.svc.Snapshot().PublishedVersionID,
	})
}

func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	version, ok := s.svc.Version(r.PathValue("id"))
	if !ok {
		writeAPIError(w, http.StatusNotFound, "VERSION_NOT_FOUND", "版本不存在")
		return
	}
	writeJSON(w, http.StatusOK, version)
}

func (s *Server) handleCompare(w http.ResponseWriter, r *http.Request) {
	var req CompareRequest
	if !decodeBody(w, r, &req) {
		return
	}
	result, err := s.svc.Compare(req)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleRollback(w http.ResponseWriter, r *http.Request) {
	var req RollbackRequest
	if !decodeBody(w, r, &req) {
		return
	}
	result, err := s.svc.Rollback(r.PathValue("id"), req)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handlePublish(w http.ResponseWriter, r *http.Request) {
	var req PublishRequest
	if !decodeBody(w, r, &req) {
		return
	}
	result, err := s.svc.Publish(req)
	if err != nil {
		s.writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handlePersistence(w http.ResponseWriter, r *http.Request) {
	raw, err := s.svc.Raw()
	if err != nil {
		writeAPIError(w, http.StatusNotFound, "PERSISTENCE_UNAVAILABLE", "JSON 状态文件不可读")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *Server) writeServiceError(w http.ResponseWriter, err error) {
	var notFound *NotFoundError
	if errors.As(err, &notFound) {
		writeAPIError(w, http.StatusNotFound, "NOT_FOUND", notFound.Message)
		return
	}
	var validation *ValidationError
	if errors.As(err, &validation) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{
			"code": "VALIDATION_FAILED", "message": validation.Message, "issues": validation.Issues,
		}})
		return
	}
	var blocked *BlockedError
	if errors.As(err, &blocked) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": map[string]any{
			"code": blocked.Code, "message": blocked.Message, "detail": blocked.Detail,
		}})
		return
	}
	writeAPIError(w, http.StatusInternalServerError, "INTERNAL", err.Error())
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil && !errors.Is(err, io.EOF) {
		writeAPIError(w, http.StatusBadRequest, "BAD_REQUEST", "请求体 JSON 解析失败: "+err.Error())
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(value)
}

func writeAPIError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": message}})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.Printf("%s %s -> %d (%s)", r.Method, r.URL.RequestURI(), rec.status, time.Since(start).Round(time.Millisecond))
	})
}
