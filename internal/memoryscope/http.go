package memoryscope

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// HTTPServer 把记忆系统能力暴露为 HTTP 接口。
// 面板处理器只依赖 PanelReader 接口，不依赖具体 Service 类型。
type HTTPServer struct {
	service *Service
	panel   PanelReader
	mux     *http.ServeMux
}

// NewHTTPServer 创建 HTTP 服务，面板通过注入的 PanelReader 接口读取。
func NewHTTPServer(service *Service, panel PanelReader) *HTTPServer {
	h := &HTTPServer{service: service, panel: panel, mux: http.NewServeMux()}
	h.routes()
	return h
}

// Handler 返回可挂载的 HTTP handler。
func (h *HTTPServer) Handler() http.Handler { return h.mux }

func (h *HTTPServer) routes() {
	h.mux.HandleFunc("GET /panel", h.handlePanel)
	h.mux.HandleFunc("GET /usage", h.handleUsage)
	h.mux.HandleFunc("POST /ingest", h.handleIngest)
	h.mux.HandleFunc("POST /recall", h.handleRecall)
	h.mux.HandleFunc("POST /answer", h.handleAnswer)
	h.mux.HandleFunc("POST /grants", h.handleGrant)
	h.mux.HandleFunc("POST /revoke-memory", h.handleRevokeMemory)
	h.mux.HandleFunc("POST /revoke-grant", h.handleRevokeGrant)
}

func writeJSONResp(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, ErrInvalidScope), errors.Is(err, ErrTTLExceeded),
		errors.Is(err, ErrTTLNonPositive), errors.Is(err, ErrCandidateExpired),
		errors.Is(err, ErrErroneousCandidate), errors.Is(err, ErrMissingField):
		status = http.StatusBadRequest
	case errors.Is(err, ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, ErrGrantRequired):
		status = http.StatusForbidden
	}
	writeJSONResp(w, status, map[string]string{"error": err.Error()})
}

func (h *HTTPServer) handlePanel(w http.ResponseWriter, r *http.Request) {
	snapshot, err := h.panel.ReadPanel(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSONResp(w, http.StatusOK, snapshot)
}

func (h *HTTPServer) handleUsage(w http.ResponseWriter, r *http.Request) {
	records, err := h.service.UsageHistory(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSONResp(w, http.StatusOK, map[string]any{"usage_records": records})
}

type ingestRequest struct {
	Candidates []Candidate `json:"candidates"`
}

func (h *HTTPServer) handleIngest(w http.ResponseWriter, r *http.Request) {
	var req ingestRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONResp(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	report, err := h.service.IngestCandidates(r.Context(), SliceMock{Candidates: req.Candidates})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSONResp(w, http.StatusOK, report)
}

type recallRequest struct {
	CallerProject string  `json:"caller_project"`
	TargetProject string  `json:"target_project"`
	Scopes        []Scope `json:"scopes"`
	Key           string  `json:"key"`
}

func (q recallRequest) toQuery() RecallQuery {
	return RecallQuery{
		CallerProject: q.CallerProject,
		TargetProject: q.TargetProject,
		Scopes:        q.Scopes,
		Key:           q.Key,
	}
}

func (h *HTTPServer) handleRecall(w http.ResponseWriter, r *http.Request) {
	var req recallRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, err)
		return
	}
	memories, err := h.service.Recall(r.Context(), req.toQuery())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSONResp(w, http.StatusOK, map[string]any{"memories": memories})
}

type answerRequest struct {
	CallerProject string  `json:"caller_project"`
	TargetProject string  `json:"target_project"`
	Scopes        []Scope `json:"scopes"`
	Key           string  `json:"key"`
	Prompt        string  `json:"prompt"`
}

func (h *HTTPServer) handleAnswer(w http.ResponseWriter, r *http.Request) {
	var req answerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, err)
		return
	}
	answer, err := h.service.BuildAnswer(r.Context(),
		RecallQuery{
			CallerProject: req.CallerProject,
			TargetProject: req.TargetProject,
			Scopes:        req.Scopes,
			Key:           req.Key,
		},
		req.Prompt)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSONResp(w, http.StatusOK, answer)
}

type grantRequest struct {
	SourceProject string `json:"source_project"`
	TargetProject string `json:"target_project"`
	Reason        string `json:"reason"`
	TTLSeconds    int64  `json:"ttl_seconds"`
}

func (h *HTTPServer) handleGrant(w http.ResponseWriter, r *http.Request) {
	var req grantRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, err)
		return
	}
	grant, err := h.service.GrantAccess(r.Context(),
		req.SourceProject, req.TargetProject, req.Reason,
		time.Duration(req.TTLSeconds)*time.Second)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSONResp(w, http.StatusCreated, grant)
}

type revokeMemoryRequest struct {
	MemoryID string `json:"memory_id"`
	Reason   string `json:"reason"`
}

func (h *HTTPServer) handleRevokeMemory(w http.ResponseWriter, r *http.Request) {
	var req revokeMemoryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, err)
		return
	}
	if err := h.service.RevokeMemory(r.Context(), req.MemoryID, req.Reason); err != nil {
		writeError(w, err)
		return
	}
	writeJSONResp(w, http.StatusOK, map[string]string{"status": "revoked", "memory_id": req.MemoryID})
}

type revokeGrantRequest struct {
	GrantID string `json:"grant_id"`
}

func (h *HTTPServer) handleRevokeGrant(w http.ResponseWriter, r *http.Request) {
	var req revokeGrantRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, err)
		return
	}
	if err := h.service.RevokeGrant(r.Context(), req.GrantID); err != nil {
		writeError(w, err)
		return
	}
	writeJSONResp(w, http.StatusOK, map[string]string{"status": "revoked", "grant_id": req.GrantID})
}
