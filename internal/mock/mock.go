// Package mock carries content-comparison results through a local mock
// HTTP service. The comparison verdicts live in a JSON fixture and are
// served over net/http (standard library); the health checker talks to it
// over HTTP so the mock boundary is explicit.
package mock

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/lsafjasf/20261204/indexhealth/internal/model"
)

// Fixture is the persisted mock comparison dataset.
type Fixture struct {
	Service string                 `json:"service"`
	Note    string                 `json:"note"`
	Results []model.MockComparison `json:"results"`
}

// CompareRequest is the POST /v1/content/compare payload.
type CompareRequest struct {
	Documents []CompareDoc `json:"documents"`
}

// CompareDoc identifies one document and the hash observed in the index.
type CompareDoc struct {
	ID   string `json:"id"`
	Hash string `json:"hash"`
}

// CompareResponse is the mock comparison payload.
type CompareResponse struct {
	Results []model.MockComparison `json:"results"`
}

// Server is an in-process local mock HTTP server.
type Server struct {
	hs      *httptest.Server
	mu      sync.RWMutex
	fixture *Fixture
}

// LoadFixture reads a mock fixture file.
func LoadFixture(path string) (*Fixture, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read mock fixture %s: %w", path, err)
	}
	var fx Fixture
	if err := json.Unmarshal(data, &fx); err != nil {
		return nil, fmt.Errorf("parse mock fixture %s: %w", path, err)
	}
	return &fx, nil
}

// NewServer builds a mock server backed by fx without starting it.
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

// Close shuts the mock server down.
func (s *Server) Close() { s.hs.Close() }

// Fixture returns the loaded fixture.
func (s *Server) Fixture() *Fixture {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.fixture
}

// Handler exposes the mock endpoints (also usable with a real http.Server).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"service": "local-content-mock", "status": "ok", "at": time.Now().UTC(),
		})
	})
	mux.HandleFunc("GET /v1/content/results", func(w http.ResponseWriter, _ *http.Request) {
		s.mu.RLock()
		fx := s.fixture
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, fx)
	})
	mux.HandleFunc("POST /v1/content/compare", s.handleCompare)
	return mux
}

func (s *Server) handleCompare(w http.ResponseWriter, r *http.Request) {
	var req CompareRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request: " + err.Error()})
		return
	}
	s.mu.RLock()
	byID := map[string]model.MockComparison{}
	for _, res := range s.fixture.Results {
		byID[res.DocID] = res
	}
	s.mu.RUnlock()

	results := make([]model.MockComparison, 0, len(req.Documents))
	for _, doc := range req.Documents {
		res, ok := byID[doc.ID]
		if !ok {
			res = model.MockComparison{
				DocID: doc.ID, Verdict: "missing", Source: "local-mock-default",
				Note: "mock 夹具中没有该文档的比对结果",
			}
			results = append(results, res)
			continue
		}
		res.Source = "local-mock-fixture"
		// The mock carries the comparison baseline (expected content hash)
		// and returns the verdict derived from the hash observed in the index.
		switch {
		case doc.Hash == "":
			res.Verdict = "missing"
			res.ObservedHash = ""
		case res.ExpectedHash != "":
			res.ObservedHash = doc.Hash
			if doc.Hash == res.ExpectedHash {
				res.Verdict = "equal"
			} else {
				res.Verdict = "modified"
			}
		default:
			res.ObservedHash = doc.Hash
		}
		results = append(results, res)
	}
	writeJSON(w, http.StatusOK, CompareResponse{Results: results})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Client is the HTTP client for the local mock.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// NewClient creates a mock client.
func NewClient(baseURL string) *Client {
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), HTTP: &http.Client{Timeout: 10 * time.Second}}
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

// Compare sends document hashes to the mock and returns comparison results.
func (c *Client) Compare(ctx context.Context, docs []CompareDoc) ([]model.MockComparison, error) {
	body, err := json.Marshal(CompareRequest{Documents: docs})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/v1/content/compare", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call mock compare: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("mock compare status %s: %s", resp.Status, string(data))
	}
	var out CompareResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("decode mock response: %w", err)
	}
	return out.Results, nil
}

// DefaultFixturePath returns the conventional fixture location under root.
func DefaultFixturePath(root string) string {
	return filepath.Join(root, "mock", "content_compare.json")
}
