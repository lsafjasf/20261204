package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"escsearch/internal/store"
	"escsearch/internal/strategy"
)

// Handler 组装引擎、存储与会话生命周期管理。
type Handler struct {
	engine   *strategy.Engine
	store    *store.FileStore
	mu       sync.Mutex
	sessions map[string]*strategy.Session
	runners  map[string]context.CancelFunc
	budget   int
}

// NewHandler 创建 API 处理器并恢复磁盘上的会话索引。
func NewHandler(engine *strategy.Engine, fileStore *store.FileStore, budget int) *Handler {
	h := &Handler{
		engine:   engine,
		store:    fileStore,
		sessions: map[string]*strategy.Session{},
		runners:  map[string]context.CancelFunc{},
		budget:   budget,
	}
	if existing, err := fileStore.List(); err == nil {
		for i := range existing {
			session := existing[i]
			h.sessions[session.ID] = &session
		}
	}
	return h
}

// Routes 注册全部 HTTP 路由（Go 1.22+ 的方法+路径模式，go 1.24 可用）。
func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.health)
	mux.HandleFunc("GET /", h.dashboard)
	mux.HandleFunc("GET /api/sessions", h.listSessions)
	mux.HandleFunc("POST /api/sessions", h.createSession)
	mux.HandleFunc("GET /api/sessions/{id}", h.getSession)
	mux.HandleFunc("GET /api/sessions/{id}/decisions", h.getDecisions)
	mux.HandleFunc("POST /api/sessions/{id}/pause", h.pauseSession)
	mux.HandleFunc("POST /api/sessions/{id}/resume", h.resumeSession)
	mux.HandleFunc("POST /api/sessions/{id}/cancel", h.cancelSession)
	mux.HandleFunc("GET /api/strategy", h.strategyPage)
	return mux
}

func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type createRequest struct {
	Query  string `json:"query"`
	Budget int    `json:"budget"`
}

func (h *Handler) createSession(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体不是合法 JSON")
		return
	}
	if req.Query == "" {
		writeError(w, http.StatusBadRequest, "query 不能为空")
		return
	}
	budget := req.Budget
	if budget <= 0 {
		budget = h.budget
	}
	session := &strategy.Session{
		ID:             newSessionID(),
		Query:          req.Query,
		Status:         strategy.StatusRunning,
		BudgetTotal:    budget,
		BudgetLeft:     budget,
		ConfidenceGate: strategy.DefaultConfidenceGate,
		CurrentLevel:   int(strategy.LevelBasicRecall),
		Decisions:      []strategy.Decision{},
		SeenDocs:       map[string]bool{},
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
	}
	h.mu.Lock()
	h.sessions[session.ID] = session
	ctx, cancel := context.WithCancel(context.Background())
	h.runners[session.ID] = cancel
	h.mu.Unlock()

	if err := h.store.Save(session.Snapshot()); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	go h.runSession(ctx, session)
	writeJSON(w, http.StatusCreated, session.Snapshot())
}

func (h *Handler) runSession(ctx context.Context, session *strategy.Session) {
	err := h.engine.Run(ctx, session)
	h.mu.Lock()
	defer h.mu.Unlock()
	if err != nil && session.Status == strategy.StatusRunning {
		session.MutexLock()
		if ctx.Err() != nil {
			session.Status = strategy.StatusCanceled
			session.Error = "会话已取消"
		} else {
			session.Status = strategy.StatusFailed
			session.Error = err.Error()
		}
		session.UpdatedAt = time.Now()
		snapshot := session.SnapshotLocked()
		session.MutexUnlock()
		_ = h.store.Save(snapshot)
	}
	delete(h.runners, session.ID)
}

func (h *Handler) listSessions(w http.ResponseWriter, _ *http.Request) {
	h.mu.Lock()
	ids := make([]string, 0, len(h.sessions))
	for id := range h.sessions {
		ids = append(ids, id)
	}
	h.mu.Unlock()
	sessions := make([]strategy.Session, 0, len(ids))
	for _, id := range ids {
		session, err := h.store.Load(id)
		if err == nil {
			sessions = append(sessions, session)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
}

func (h *Handler) getSession(w http.ResponseWriter, r *http.Request) {
	session, ok := h.lookup(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, session)
}

func (h *Handler) getDecisions(w http.ResponseWriter, r *http.Request) {
	session, ok := h.lookup(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sessionId": session.ID,
		"decisions": session.Decisions,
	})
}

func (h *Handler) pauseSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	h.engine.Pause(id)
	h.mu.Lock()
	session, ok := h.sessions[id]
	h.mu.Unlock()
	if !ok {
		writeError(w, http.StatusNotFound, "会话不存在")
		return
	}
	session.MutexLock()
	session.Status = strategy.StatusPaused
	session.UpdatedAt = time.Now()
	snapshot := session.SnapshotLocked()
	session.MutexUnlock()
	_ = h.store.Save(snapshot)
	writeJSON(w, http.StatusOK, map[string]string{"status": "paused", "sessionId": id})
}

func (h *Handler) resumeSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	h.mu.Lock()
	session, ok := h.sessions[id]
	h.mu.Unlock()
	if !ok {
		writeError(w, http.StatusNotFound, "会话不存在")
		return
	}
	h.engine.Resume(id)
	session.MutexLock()
	session.Status = strategy.StatusRunning
	session.UpdatedAt = time.Now()
	snapshot := session.SnapshotLocked()
	session.MutexUnlock()
	_ = h.store.Save(snapshot)
	writeJSON(w, http.StatusOK, map[string]string{"status": "running", "sessionId": id})
}

func (h *Handler) cancelSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	h.mu.Lock()
	cancel, ok := h.runners[id]
	session, exists := h.sessions[id]
	h.mu.Unlock()
	if !exists {
		writeError(w, http.StatusNotFound, "会话不存在")
		return
	}
	if ok {
		cancel()
	}
	h.engine.Resume(id) // 解除可能的暂停，让 ctx 取消立即生效
	session.MutexLock()
	session.Status = strategy.StatusCanceled
	session.UpdatedAt = time.Now()
	snapshot := session.SnapshotLocked()
	session.MutexUnlock()
	_ = h.store.Save(snapshot)
	writeJSON(w, http.StatusOK, map[string]string{"status": "canceled", "sessionId": id})
}

func (h *Handler) lookup(w http.ResponseWriter, r *http.Request) (strategy.Session, bool) {
	id := r.PathValue("id")
	session, err := h.store.Load(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "会话不存在")
		return strategy.Session{}, false
	}
	return session, true
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func newSessionID() string {
	return fmt.Sprintf("sess-%d", time.Now().UnixNano())
}
