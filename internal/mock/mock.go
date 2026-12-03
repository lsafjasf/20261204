// Package mock implements the local mock license-portal service.
//
// It serves the human-readable license pages through HTTP and returns
// replacement-source suggestions for conflicting citations. The audit
// service talks to it over real HTTP (net/http from the Go 1.24 standard
// library), so the mock boundary is explicit and testable. All verdicts and
// pages live in a JSON fixture; there is no external network dependency.
package mock

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/lsafjasf/20261204/licenseaudit/internal/model"
)

// ServiceName is the mock service identity.
const ServiceName = "local-license-mock"

// PageFixture is one license page body stored in the fixture.
type PageFixture struct {
	SourceID  string `json:"source_id"`
	LicenseID string `json:"license_id"`
	Title     string `json:"title"`
	PageURL   string `json:"page_url"`
	Language  string `json:"language"`
	Body      string `json:"body"`
}

// SuggestRule maps a conflicting source to ordered replacement catalog ids.
type SuggestRule struct {
	SourceID            string   `json:"source_id"`
	CitationID          string   `json:"citation_id,omitempty"`
	ReplacementIDs      []string `json:"replacement_ids"`
	NoReplacementReason string   `json:"no_replacement_reason,omitempty"`
	Note                string   `json:"note,omitempty"`
}

// Fixture is the persisted mock dataset.
type Fixture struct {
	Service string              `json:"service"`
	Version string              `json:"version"`
	Note    string              `json:"note"`
	Pages   []PageFixture       `json:"pages"`
	Catalog []model.Replacement `json:"catalog"`
	Rules   []SuggestRule       `json:"rules"`
}

// LoadFixture reads a mock fixture JSON file.
func LoadFixture(path string) (*Fixture, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read mock fixture %s: %w", path, err)
	}
	var fx Fixture
	if err := json.Unmarshal(data, &fx); err != nil {
		return nil, fmt.Errorf("parse mock fixture %s: %w", path, err)
	}
	if fx.Service == "" {
		fx.Service = ServiceName
	}
	if fx.Version == "" {
		fx.Version = "mock-v1"
	}
	return &fx, nil
}

// DefaultFixturePath returns the conventional fixture location under root.
func DefaultFixturePath(root string) string {
	return filepath.Join(root, "mock", "license_mock.json")
}

// Server is an in-process local mock HTTP server.
type Server struct {
	hs      *httptest.Server
	mu      sync.RWMutex
	fixture *Fixture
}

// NewServer builds and starts an in-process mock server backed by fx.
func NewServer(fx *Fixture) *Server {
	s := &Server{fixture: fx}
	s.hs = httptest.NewServer(s.Handler())
	return s
}

// StartFile loads the fixture at path and starts the mock server.
func StartFile(path string) (*Server, error) {
	fx, err := LoadFixture(path)
	if err != nil {
		return nil, err
	}
	return NewServer(fx), nil
}

// URL returns the base URL of the running mock.
func (s *Server) URL() string { return s.hs.URL }

// Close shuts the in-process mock server down.
func (s *Server) Close() { s.hs.Close() }

// Fixture returns the loaded fixture.
func (s *Server) Fixture() *Fixture {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.fixture
}

// Handler exposes the mock endpoints (also used by the standalone server).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"service": ServiceName, "status": "ok", "at": time.Now().UTC(),
		})
	})
	mux.HandleFunc("GET /v1/license-pages/{sourceID}", s.handleLicensePage)
	mux.HandleFunc("POST /v1/license/suggest-replacements", s.handleSuggest)
	mux.HandleFunc("GET /v1/fixture", func(w http.ResponseWriter, _ *http.Request) {
		s.mu.RLock()
		fx := s.fixture
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, fx)
	})
	return mux
}

func (s *Server) handleLicensePage(w http.ResponseWriter, r *http.Request) {
	sourceID := r.PathValue("sourceID")
	s.mu.RLock()
	var page *PageFixture
	for i := range s.fixture.Pages {
		if s.fixture.Pages[i].SourceID == sourceID {
			page = &s.fixture.Pages[i]
			break
		}
	}
	fxVersion := s.fixture.Version
	s.mu.RUnlock()
	if page == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{
			"error": fmt.Sprintf("mock 中没有来源 %q 的许可证页", sourceID),
		})
		return
	}
	sum := sha256.Sum256([]byte(page.Body))
	writeJSON(w, http.StatusOK, model.LicensePage{
		SourceID:   page.SourceID,
		LicenseID:  page.LicenseID,
		Title:      page.Title,
		PageURL:    page.PageURL,
		Language:   page.Language,
		Body:       page.Body,
		Excerpt:    excerpt(page.Body, 160),
		SHA256:     hex.EncodeToString(sum[:]),
		Via:        ServiceName + "/" + fxVersion,
		StatusCode: http.StatusOK,
		FetchedAt:  time.Now().UTC(),
	})
}

func (s *Server) handleSuggest(w http.ResponseWriter, r *http.Request) {
	var req model.SuggestRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request: " + err.Error()})
		return
	}
	s.mu.RLock()
	fx := s.fixture
	s.mu.RUnlock()

	rule := findRule(fx.Rules, req)
	resp := model.SuggestResponse{
		CitationID:  req.CitationID,
		SourceID:    req.SourceID,
		MockVersion: fx.Version,
		Suggestions: []model.Replacement{},
	}
	if rule != nil {
		resp.NoReplacementReason = rule.NoReplacementReason
		catalog := map[string]model.Replacement{}
		for _, rep := range fx.Catalog {
			catalog[rep.SourceID] = rep
		}
		for _, id := range rule.ReplacementIDs {
			rep, ok := catalog[id]
			if !ok {
				continue
			}
			resp.Suggestions = append(resp.Suggestions, rep)
		}
	} else {
		resp.NoReplacementReason = "本地 mock 未配置该冲突来源的替换建议规则"
	}
	writeJSON(w, http.StatusOK, resp)
}

func findRule(rules []SuggestRule, req model.SuggestRequest) *SuggestRule {
	for i := range rules {
		if rules[i].SourceID == req.SourceID {
			return &rules[i]
		}
	}
	for i := range rules {
		if req.CitationID != "" && rules[i].CitationID == req.CitationID {
			return &rules[i]
		}
	}
	return nil
}

func excerpt(body string, maxRunes int) string {
	compact := strings.Join(strings.Fields(body), " ")
	runes := []rune(compact)
	if len(runes) <= maxRunes {
		return compact
	}
	return string(runes[:maxRunes]) + "…"
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// RunStandalone serves the fixture over a real http.Server until ctx done.
func RunStandalone(ctx context.Context, addr string, fx *Fixture) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           NewServer(fx).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

// Client is the HTTP client for the local mock service.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// NewClient creates a mock HTTP client.
func NewClient(baseURL string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		HTTP:    &http.Client{Timeout: 15 * time.Second},
	}
}

// Ping checks mock availability.
func (c *Client) Ping(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("mock health: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("mock health returned %s", resp.Status)
	}
	return nil
}

// FetchLicensePage reads the license page for one source through HTTP.
func (c *Client) FetchLicensePage(ctx context.Context, sourceID string) (model.LicensePage, error) {
	pageURL := c.BaseURL + "/v1/license-pages/" + url.PathEscape(sourceID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return model.LicensePage{}, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return model.LicensePage{}, fmt.Errorf("读取许可证页接口: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return model.LicensePage{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return model.LicensePage{}, fmt.Errorf("许可证页接口返回 %s: %s", resp.Status, truncate(string(data), 200))
	}
	var page model.LicensePage
	if err := json.Unmarshal(data, &page); err != nil {
		return model.LicensePage{}, fmt.Errorf("解码许可证页响应: %w", err)
	}
	return page, nil
}

// SuggestReplacements asks the mock for replacement source suggestions.
func (c *Client) SuggestReplacements(ctx context.Context, req model.SuggestRequest) (model.SuggestResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return model.SuggestResponse{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/v1/license/suggest-replacements", strings.NewReader(string(body)))
	if err != nil {
		return model.SuggestResponse{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return model.SuggestResponse{}, fmt.Errorf("请求替换来源建议: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return model.SuggestResponse{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return model.SuggestResponse{}, fmt.Errorf("替换建议接口返回 %s: %s", resp.Status, truncate(string(data), 200))
	}
	var out model.SuggestResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return model.SuggestResponse{}, fmt.Errorf("解码替换建议响应: %w", err)
	}
	return out, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
