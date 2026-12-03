package httpapi

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"knowledge-retrieval-experiment/internal/experiment"
)

const sessionCookieName = "kq_session"

//go:embed assets/*
var embeddedAssets embed.FS

type Server struct {
	store  *experiment.Store
	logger *slog.Logger
}

func New(store *experiment.Store, logger *slog.Logger) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	server := &Server{store: store, logger: logger}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", server.handleHealth)
	mux.HandleFunc("POST /api/session", server.handleSession)
	mux.HandleFunc("GET /api/experiment", server.handleExperiment)
	mux.HandleFunc("POST /api/ask", server.handleAsk)
	mux.HandleFunc("POST /api/versions", server.handleCreateVersion)
	mux.HandleFunc("GET /api/export", server.handleExport)
	mux.HandleFunc("GET /", server.handleIndex)
	mux.Handle("GET /assets/", http.StripPrefix(
		"/assets/",
		http.FileServer(http.FS(mustAssets())),
	))
	return server.securityHeaders(server.recoverPanic(mux))
}

func mustAssets() fs.FS {
	sub, err := fs.Sub(embeddedAssets, "assets")
	if err != nil {
		panic(err)
	}
	return sub
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	content, err := embeddedAssets.ReadFile("assets/index.html")
	if err != nil {
		s.internalError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(content)
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				s.logger.Error("panic serving request", "method", r.Method, "path", r.URL.Path, "panic", recovered)
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "服务内部错误"})
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("请求体不能为空")
		}
		return fmt.Errorf("请求 JSON 无效: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("请求体只能包含一个 JSON 对象")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(value)
}

func (s *Server) writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func (s *Server) internalError(w http.ResponseWriter, err error) {
	s.logger.Error("request failed", "error", err)
	s.writeError(w, http.StatusInternalServerError, "服务内部错误")
}

func (s *Server) handleStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, experiment.ErrSessionNotFound):
		s.writeError(w, http.StatusUnauthorized, "会话不存在，请刷新页面重新建立会话")
	case errors.Is(err, experiment.ErrVersionNotFound):
		s.writeError(w, http.StatusNotFound, "实验版本不存在")
	default:
		message := err.Error()
		if isValidationError(message) {
			s.writeError(w, http.StatusBadRequest, message)
			return
		}
		s.internalError(w, err)
	}
}

func isValidationError(message string) bool {
	return strings.Contains(message, "required") ||
		strings.Contains(message, "must be") ||
		strings.Contains(message, "exceeds") ||
		strings.Contains(message, "invalid") ||
		strings.Contains(message, "strategy") ||
		strings.Contains(message, "traffic") ||
		strings.Contains(message, "config")
}

func setSessionCookie(w http.ResponseWriter, sessionID string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sessionID,
		Path:     "/",
		MaxAge:   365 * 24 * 60 * 60,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func sessionIDFrom(r *http.Request) string {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(cookie.Value)
}

func parseLimit(raw string) int {
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return 100
	}
	if value > 500 {
		return 500
	}
	return value
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	var input struct {
		UserID string `json:"user_id"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	session, err := s.store.GetOrCreateSession(sessionIDFrom(r), input.UserID)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	version, err := s.store.CurrentVersion()
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	setSessionCookie(w, session.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"session":         session,
		"current_version": version,
	})
}

func (s *Server) handleExperiment(w http.ResponseWriter, r *http.Request) {
	versionID := r.URL.Query().Get("version")
	limit := parseLimit(r.URL.Query().Get("limit"))
	readback, err := s.store.Readback(versionID, limit)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	current, err := s.store.CurrentVersion()
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":         readback.Version,
		"report":          readback.Report,
		"results":         readback.Results,
		"versions":        readback.Versions,
		"current_version": current.ID,
		"storage_path":    s.store.DataPath(),
	})
}

func (s *Server) handleAsk(w http.ResponseWriter, r *http.Request) {
	sessionID := sessionIDFrom(r)
	if sessionID == "" {
		s.writeError(w, http.StatusUnauthorized, "缺少实验会话，请先初始化会话")
		return
	}
	var input struct {
		Question string `json:"question"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	result, report, version, err := s.store.Ask(sessionID, input.Question)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"result":  result,
		"report":  report,
		"version": version,
	})
}

func (s *Server) handleCreateVersion(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Note            string                      `json:"note"`
		TrafficPercentA int                         `json:"traffic_percent_a"`
		ConfigA         *experiment.RetrievalConfig `json:"config_a"`
		ConfigB         *experiment.RetrievalConfig `json:"config_b"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if input.TrafficPercentA == 0 {
		input.TrafficPercentA = experiment.DefaultTrafficPercent
	}
	configA := experiment.RetrievalConfig{
		Strategy:    "hybrid",
		TopK:        experiment.DefaultTopK,
		Description: "向量语义与关键词混合召回",
	}
	configB := experiment.RetrievalConfig{
		Strategy:    "lexical",
		TopK:        experiment.DefaultTopK,
		Description: "纯关键词倒排召回",
	}
	if input.ConfigA != nil {
		configA = *input.ConfigA
	}
	if input.ConfigB != nil {
		configB = *input.ConfigB
	}
	version, err := s.store.CreateVersion(input.Note, configA, configB, input.TrafficPercentA)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	s.logger.Info("experiment version switched", "version", version.ID)
	writeJSON(w, http.StatusCreated, map[string]any{
		"version": version,
		"message": "新版本已生效，旧版本结果保持不变",
	})
}

func (s *Server) handleExport(w http.ResponseWriter, _ *http.Request) {
	content, err := s.store.ExportJSON()
	if err != nil {
		s.internalError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="retrieval-experiment.json"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(content)
}
