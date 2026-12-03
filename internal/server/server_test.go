package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"xling/internal/glossary"
	"xling/internal/langdetect"
	"xling/internal/mock"
	"xling/internal/retrieval"
	"xling/internal/termlock"
)

func newTestServer(t *testing.T) (http.Handler, *termlock.Store) {
	t.Helper()
	g := glossary.Build(glossary.Seed())
	locks, err := termlock.Load(filepath.Join(t.TempDir(), "locks.json"))
	if err != nil {
		t.Fatalf("load locks: %v", err)
	}
	engine := retrieval.New(mock.Corpus(), g, locks)
	return New(engine, locks, g), locks
}

func doJSON(t *testing.T, handler http.Handler, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	var decoded map[string]any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
			t.Fatalf("decode response %q: %v", rec.Body.String(), err)
		}
	}
	return rec.Code, decoded
}

func TestSearchAndRerunFlow(t *testing.T) {
	handler, _ := newTestServer(t)

	status, payload := doJSON(t, handler, http.MethodPost, "/api/search", map[string]any{
		"query": "container backup",
	})
	if status != http.StatusOK {
		t.Fatalf("search status = %d payload = %v", status, payload)
	}
	if payload["questionLanguage"] != string(langdetect.English) {
		t.Fatalf("unexpected question language: %v", payload["questionLanguage"])
	}
	queryID, _ := payload["queryId"].(string)
	if queryID == "" {
		t.Fatal("missing query id")
	}

	status, lockPayload := doJSON(t, handler, http.MethodPost, "/api/locks", map[string]any{
		"term":       "container",
		"source":     "en",
		"target":     "zh",
		"lockedText": "集装箱",
	})
	if status != http.StatusOK {
		t.Fatalf("lock status = %d payload = %v", status, lockPayload)
	}

	status, rerunPayload := doJSON(t, handler, http.MethodPost, "/api/rerun/"+queryID, nil)
	if status != http.StatusOK {
		t.Fatalf("rerun status = %d payload = %v", status, rerunPayload)
	}
	if rerunPayload["rerunOf"] != queryID {
		t.Fatalf("rerunOf = %v, want %s", rerunPayload["rerunOf"], queryID)
	}

	rewrite, _ := rerunPayload["rewrite"].(map[string]any)
	byTarget, _ := rewrite["byTarget"].(map[string]any)
	zhText, _ := byTarget["zh"].(string)
	if zhText == "" || !contains(zhText, "集装箱") {
		t.Fatalf("locked term not used in rerun rewrite: %q", zhText)
	}
}

func TestConflictsAndLocksEndpoints(t *testing.T) {
	handler, _ := newTestServer(t)

	status, payload := doJSON(t, handler, http.MethodGet, "/api/conflicts", nil)
	if status != http.StatusOK {
		t.Fatalf("conflicts status = %d", status)
	}
	conflicts, _ := payload["conflicts"].([]any)
	if len(conflicts) == 0 {
		t.Fatal("expected seeded conflicts")
	}

	status, locksPayload := doJSON(t, handler, http.MethodGet, "/api/locks", nil)
	if status != http.StatusOK || len(locksPayload["locks"].([]any)) != 0 {
		t.Fatalf("expected empty locks, got %d payload = %v", status, locksPayload)
	}

	status, badPayload := doJSON(t, handler, http.MethodPost, "/api/locks", map[string]any{
		"term": "x",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("expected 400 for incomplete lock, got %d %v", status, badPayload)
	}
}

func TestDeleteAndRerunNotFound(t *testing.T) {
	handler, _ := newTestServer(t)

	doJSON(t, handler, http.MethodPost, "/api/locks", map[string]any{
		"term": "latency", "source": "en", "target": "zh", "lockedText": "延迟",
	})
	status, payload := doJSON(t, handler, http.MethodDelete, "/api/locks", map[string]any{
		"term": "latency", "source": "en", "target": "zh",
	})
	if status != http.StatusOK {
		t.Fatalf("delete status = %d payload = %v", status, payload)
	}

	status, payload = doJSON(t, handler, http.MethodPost, "/api/rerun/qzzz", nil)
	if status != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown rerun, got %d %v", status, payload)
	}
}

func TestStaticPageServed(t *testing.T) {
	handler, _ := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("index status = %d", rec.Code)
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte("跨语言检索")) {
		t.Fatalf("index page content missing: %q", rec.Body.String())
	}
}

func contains(haystack, needle string) bool {
	return bytes.Contains([]byte(haystack), []byte(needle))
}
