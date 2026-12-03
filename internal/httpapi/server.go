// Package httpapi 提供基于标准库 net/http 的历史检索页面与 JSON API。
package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/example/knowledge-retrieval/internal/knowledge"
)

// Server 持有检索与审计/快照依赖。
type Server struct {
	Retriever *knowledge.Retriever
	Audits    *knowledge.AuditStore
	Snapshots *knowledge.SnapshotStore
	Registry  *knowledge.AnswerRegistry
}

// NewMux 注册全部路由。
func (s *Server) NewMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("GET /api/query", s.handleQuery)
	mux.HandleFunc("GET /history", s.handleHistory)
	mux.HandleFunc("GET /records/{id}", s.handleRecord)
	mux.HandleFunc("GET /answers/{id}", s.handleAnswer)
	mux.HandleFunc("GET /snapshots/{name}", s.handleSnapshot)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

// handleQuery 执行按日期回看的检索：GET /api/query?q=...&date=YYYY-MM-DD
func (s *Server) handleQuery(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	if q == "" {
		writeError(w, http.StatusBadRequest, errors.New("缺少查询参数 q"))
		return
	}
	at, err := knowledge.ParseDate(r.URL.Query().Get("date"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	answer, err := s.Retriever.RetrieveAt(q, at)
	if err != nil {
		status := http.StatusUnprocessableEntity
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, answer)
}
