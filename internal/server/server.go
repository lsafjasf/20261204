// Package server 基于 Go 1.24 标准库 net/http 暴露路由、切换、
// 租约与记录查询 API，并托管切换控制台页面。
package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/lsafjasf/20261204/internal/handoff"
	"github.com/lsafjasf/20261204/internal/lease"
	"github.com/lsafjasf/20261204/internal/model"
	"github.com/lsafjasf/20261204/internal/router"
	"github.com/lsafjasf/20261204/internal/store"
	"github.com/lsafjasf/20261204/mock"
	webassets "github.com/lsafjasf/20261204/web"
)

// Server 聚合全部依赖并提供 HTTP 处理器。
type Server struct {
	reg *mock.Registry
	rt  *router.Router
	lm  *lease.Manager
	st  *store.Store
	sw  *handoff.Service
	log *slog.Logger
}

// Deps 是构造 Server 的依赖集合。
type Deps struct {
	Registry *mock.Registry
	Router   *router.Router
	Leases   *lease.Manager
	Store    *store.Store
	Switch   *handoff.Service
	Logger   *slog.Logger
}

// New 创建 Server。
func New(d Deps) *Server {
	logger := d.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{
		reg: d.Registry, rt: d.Router, lm: d.Leases,
		st: d.Store, sw: d.Switch, log: logger,
	}
}

// Handler 构建带中间件与全部路由的 http.Handler。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /", s.handleIndex)
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /mock/capabilities.json", s.handleMockRaw)

	mux.HandleFunc("GET /api/agents", s.handleAgents)
	mux.HandleFunc("POST /api/route", s.handleRoute)

	mux.HandleFunc("POST /api/switches", s.handleSwitch)
	mux.HandleFunc("GET /api/switches", s.handleListSwitches)
	mux.HandleFunc("GET /api/switches/{id}", s.handleGetSwitch)
	mux.HandleFunc("GET /api/switches/{id}/verify", s.handleVerify)

	mux.HandleFunc("POST /switches", s.handleSwitchForm)
	mux.HandleFunc("GET /switches/{id}", s.handleRecordPage)

	mux.HandleFunc("GET /api/leases", s.handleListLeases)
	mux.HandleFunc("POST /api/leases/claim", s.handleClaimLease)
	mux.HandleFunc("POST /api/leases/release", s.handleReleaseLease)

	apiNotFound := func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "API 路径不存在: "+r.URL.Path)
	}
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		mux.HandleFunc(method+" /api/", apiNotFound)
	}

	return s.recoverer(s.loggerMiddleware(mux))
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(webassets.IndexHTML)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":      "ok",
		"time":        time.Now().UTC(),
		"records":     s.st.Count(),
		"mock_source": s.reg.Snapshot().Source,
		"agents":      len(s.reg.Agents()),
	})
}

func (s *Server) handleMockRaw(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Mock-Source", "local-mock")
	_, _ = w.Write(s.reg.Raw())
}

func (s *Server) handleAgents(w http.ResponseWriter, r *http.Request) {
	snap := s.reg.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"source":       snap.Source,
		"generated_at": snap.GeneratedAt,
		"task_types":   snap.TaskTypes,
		"agents":       snap.Agents,
	})
}

func (s *Server) handleRoute(w http.ResponseWriter, r *http.Request) {
	task, err := decodeTask(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	decision := s.rt.Route(task, nil)
	writeJSON(w, http.StatusOK, decision)
}

func (s *Server) handleSwitch(w http.ResponseWriter, r *http.Request) {
	var req handoff.Request
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求 JSON 解析失败: "+err.Error())
		return
	}
	result, err := s.sw.Switch(req)
	if err != nil {
		writeSwitchError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleListSwitches(w http.ResponseWriter, r *http.Request) {
	records := s.st.ListNewest()
	writeJSON(w, http.StatusOK, map[string]any{"count": len(records), "records": records})
}

func (s *Server) handleGetSwitch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	record, ok := s.st.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "切换记录不存在: "+id)
		return
	}
	writeJSON(w, http.StatusOK, record)
}

func (s *Server) handleVerify(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	record, ok := s.st.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "切换记录不存在: "+id)
		return
	}
	valid := record.VerifyReceipt()
	expected := record.ContentChecksum()
	actual := ""
	if record.Receipt != nil {
		actual = record.Receipt.Checksum
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"record_id":         id,
		"valid":             valid,
		"algorithm":         "sha256",
		"expected_checksum": expected,
		"receipt_checksum":  actual,
	})
}

func (s *Server) handleListLeases(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"leases": s.lm.List()})
}

type claimRequest struct {
	SideEffectKey string `json:"side_effect_key"`
	AgentID       string `json:"agent_id"`
	TTLSeconds    int    `json:"ttl_seconds"`
}

func (s *Server) handleClaimLease(w http.ResponseWriter, r *http.Request) {
	var req claimRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求 JSON 解析失败: "+err.Error())
		return
	}
	ttl := time.Duration(req.TTLSeconds) * time.Second
	if req.TTLSeconds <= 0 {
		ttl = handoff.DefaultLeaseTTL
	}
	l, err := s.lm.Claim(req.SideEffectKey, req.AgentID, "api-claim", ttl)
	if err != nil {
		var conflict *lease.ConflictError
		if errors.As(err, &conflict) {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error": err.Error(), "lease": conflictOwnerLease(s.lm, req.SideEffectKey),
			})
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"lease": l})
}

type releaseRequest struct {
	SideEffectKey string `json:"side_effect_key"`
	AgentID       string `json:"agent_id"`
}

func (s *Server) handleReleaseLease(w http.ResponseWriter, r *http.Request) {
	var req releaseRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求 JSON 解析失败: "+err.Error())
		return
	}
	if err := s.lm.Release(req.SideEffectKey, req.AgentID); err != nil {
		if errors.Is(err, lease.ErrNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"released": req.SideEffectKey})
}

func conflictOwnerLease(lm *lease.Manager, key string) any {
	if l, ok := lm.Get(key); ok {
		return l
	}
	return nil
}

func decodeTask(w http.ResponseWriter, r *http.Request) (model.Task, error) {
	body := http.MaxBytesReader(w, r.Body, 1<<20)
	var task model.Task
	if err := json.NewDecoder(body).Decode(&task); err != nil {
		return model.Task{}, errors.New("任务 JSON 解析失败: " + err.Error())
	}
	if task.Type == "" {
		return model.Task{}, errors.New("task.type 不能为空")
	}
	return task, nil
}

func writeSwitchError(w http.ResponseWriter, err error) {
	var ve *handoff.ValidationError
	var ce *handoff.ConflictError
	var ne *handoff.NoExecutorError
	switch {
	case errors.As(err, &ce):
		writeError(w, http.StatusConflict, err.Error())
	case errors.As(err, &ne):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.As(err, &ve):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		slog.Error("切换处理失败", "error", err)
		writeError(w, http.StatusInternalServerError, "服务器内部错误")
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg, "status": status})
}
