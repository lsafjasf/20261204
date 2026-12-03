package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"docchunker/internal/evidence"
	"docchunker/internal/service"
	"docchunker/internal/store"
)

func newTestServer(t *testing.T) (http.Handler, *store.Store) {
	t.Helper()
	st := store.New(filepath.Join(t.TempDir(), "proj"))
	svc := service.New(st, evidence.NewMockProvider())
	return New(svc, st).Handler(), st
}

func do(t *testing.T, h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAPIWorkflow(t *testing.T) {
	h, _ := newTestServer(t)

	rec := do(t, h, http.MethodPost, "/api/source", map[string]string{
		"name": "doc.md",
		"text": "First sentence. Second sentence!\n\n| A |\n| --- |\n| 1 |\n",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("source upload: %d %s", rec.Code, rec.Body.String())
	}

	if rec := do(t, h, http.MethodGet, "/api/blocks", nil); rec.Code != http.StatusOK {
		t.Fatalf("list blocks: %d", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/api/evidence", nil); rec.Code != http.StatusOK {
		t.Fatalf("list evidence: %d", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/api/report", nil); rec.Code != http.StatusOK {
		t.Fatalf("get report: %d", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/", nil); rec.Code != http.StatusOK {
		t.Fatalf("inspection page: %d", rec.Code)
	}

	// Confirm an edge, then correcting the same block must be rejected.
	if rec := do(t, h, http.MethodPost, "/api/blocks/B0001/confirm?edge=start", struct{}{}); rec.Code != http.StatusOK {
		t.Fatalf("confirm: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(t, h, http.MethodPost, "/api/blocks/B0001/correct", map[string]int{
		"newStart": 1, "newEnd": 5,
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("confirmed boundary should reject correction, got %d", rec.Code)
	}

	rec = do(t, h, http.MethodPost, "/api/resegment", map[string]int{"from": 0, "to": 100000})
	if rec.Code != http.StatusOK {
		t.Fatalf("resegment: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(t, h, http.MethodPost, "/api/replay", map[string]string{"blockId": ""})
	if rec.Code != http.StatusOK {
		t.Fatalf("replay: %d %s", rec.Code, rec.Body.String())
	}
}
