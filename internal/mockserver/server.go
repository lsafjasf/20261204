// Package mockserver 用 net/http/httptest 提供两路本地 mock 模型。
// 两路模型暴露完全相同的 Schema，并各自记录真实发生的资源消耗，
// 包括被对冲取消时已经产生的部分消耗。
package mockserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"time"

	"hedge/internal/schema"
)

// Config 描述一个 mock 模型实例的行为。
type Config struct {
	Name            string
	Latency         time.Duration
	BadSchema       bool
	BypassPermCheck bool
	DenyAll         bool
	PromptTokens    int
}

// Server 是单个 mock 模型及其资源记录存储。
type Server struct {
	config  Config
	mu      sync.Mutex
	records []schema.ResourceRecord
	http    *httptest.Server
}

// New 启动一个本地 httptest mock 模型。
func New(cfg Config) *Server {
	if cfg.PromptTokens <= 0 {
		cfg.PromptTokens = 10
	}
	s := &Server{config: cfg}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat", s.handleChat)
	mux.HandleFunc("/resources", s.handleResources)
	s.http = httptest.NewServer(mux)
	return s
}

// URL 返回 mock 模型的基础地址。
func (s *Server) URL() string { return s.http.URL }

// Name 返回模型名。
func (s *Server) Name() string { return s.config.Name }

// Close 关闭底层 httptest 服务。
func (s *Server) Close() { s.http.Close() }

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	var req schema.Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := schema.ValidateRequest(req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.config.DenyAll || (!s.config.BypassPermCheck && !schema.PermissionAllowed(req.Role, req.AdminOp)) {
		writeError(w, http.StatusForbidden, schema.ErrPermissionDenied.Error())
		return
	}

	started := time.Now()
	timer := time.NewTimer(s.config.Latency)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-r.Context().Done():
		// 对冲落败方被取消：生成已经部分进行，按一半输出记录实际消耗。
		usage := s.usageFor(0.5)
		s.appendRecord(schema.ResourceRecord{
			RequestID: req.RequestID,
			Model:     s.config.Name,
			Usage:     usage,
			Canceled:  true,
			StartedAt: started,
			EndedAt:   time.Now(),
		})
		return
	}

	usage := s.usageFor(1)
	s.appendRecord(schema.ResourceRecord{
		RequestID: req.RequestID,
		Model:     s.config.Name,
		Usage:     usage,
		Canceled:  false,
		StartedAt: started,
		EndedAt:   time.Now(),
	})

	resp := schema.Response{
		SchemaVersion: schema.SchemaVersion,
		RequestID:     req.RequestID,
		Model:         s.config.Name,
		Content:       fmt.Sprintf("%s processed: %s", s.config.Name, req.Prompt),
		Role:          req.Role,
		AdminOp:       req.AdminOp,
		Usage:         usage,
	}
	if s.config.BadSchema {
		resp.SchemaVersion = "v0-broken"
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *Server) usageFor(completionRatio float64) schema.Usage {
	completion := int(20 * completionRatio)
	return schema.Usage{
		PromptTokens:     s.config.PromptTokens,
		CompletionTokens: completion,
		TotalTokens:      s.config.PromptTokens + completion,
	}
}

func (s *Server) appendRecord(rec schema.ResourceRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = append(s.records, rec)
}

func (s *Server) handleResources(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	size, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	if size <= 0 {
		size = 50
	}
	requestID := r.URL.Query().Get("request_id")

	s.mu.Lock()
	filtered := make([]schema.ResourceRecord, 0, len(s.records))
	for _, rec := range s.records {
		if requestID == "" || rec.RequestID == requestID {
			filtered = append(filtered, rec)
		}
	}
	s.mu.Unlock()

	start := (page - 1) * size
	pageRecords := []schema.ResourceRecord{}
	if start < len(filtered) {
		end := start + size
		if end > len(filtered) {
			end = len(filtered)
		}
		pageRecords = filtered[start:end]
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(schema.ResourcePage{
		SchemaVersion: schema.SchemaVersion,
		Model:         s.config.Name,
		Page:          page,
		PageSize:      size,
		Total:         len(filtered),
		Records:       pageRecords,
	})
}

// Snapshot 返回该 mock 当前全部资源记录的副本。
func (s *Server) Snapshot() []schema.ResourceRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]schema.ResourceRecord, len(s.records))
	copy(out, s.records)
	return out
}

// FetchResourcePage 通过 HTTP 拉取指定请求的资源页，供客户端回查使用。
func FetchResourcePage(ctx context.Context, baseURL, requestID string) (schema.ResourcePage, error) {
	url := baseURL + "/resources?request_id=" + requestID
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return schema.ResourcePage{}, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return schema.ResourcePage{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return schema.ResourcePage{}, fmt.Errorf("mockserver: resource page status %d", resp.StatusCode)
	}
	var page schema.ResourcePage
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
		return schema.ResourcePage{}, err
	}
	return page, nil
}

func writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
