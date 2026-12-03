package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"multilingual-review/internal/review"
)

func newTestServer(t *testing.T) (*httptest.Server, *review.Engine) {
	t.Helper()
	store := review.NewStore(filepath.Join(t.TempDir(), "data"))
	if err := review.EnsureSeed(store); err != nil {
		t.Fatalf("seed: %v", err)
	}
	engine := review.NewEngine(store, review.DefaultThresholds())
	srv := New(engine, store)
	return httptest.NewServer(srv.Mux), engine
}

func TestReviewAPIFlow(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/reviews", "application/json", bytes.NewBufferString("{}"))
	if err != nil {
		t.Fatalf("post review: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("review status = %d", resp.StatusCode)
	}
	var report review.ReviewReport
	if err := json.NewDecoder(resp.Body).Decode(&report); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(report.Coverage) != 16 {
		t.Fatalf("coverage = %d, want 16", len(report.Coverage))
	}

	manifestResp, err := http.Post(ts.URL+"/api/reviews/"+report.ID+"/manifest", "application/json", nil)
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	defer manifestResp.Body.Close()
	if manifestResp.StatusCode != http.StatusCreated {
		t.Fatalf("manifest status = %d", manifestResp.StatusCode)
	}
	var manifest review.Manifest
	if err := json.NewDecoder(manifestResp.Body).Decode(&manifest); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	if len(manifest.Configs) != 4 {
		t.Fatalf("enabled configs = %d, want 4", len(manifest.Configs))
	}

	// A second generation manifest is required before rollback is possible.
	candidate := review.SeedCandidate()
	candidate.Version = "prompt-2026.12.1"
	candidate.Configs[1].PromptVer = "zh-CN@2026.12.1"
	body, _ := json.Marshal(map[string]any{"candidate": candidate})
	secondResp, err := http.Post(ts.URL+"/api/reviews", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("second review: %v", err)
	}
	var secondReport review.ReviewReport
	if err := json.NewDecoder(secondResp.Body).Decode(&secondReport); err != nil {
		t.Fatalf("decode second review: %v", err)
	}
	secondResp.Body.Close()

	secondManifestResp, err := http.Post(ts.URL+"/api/reviews/"+secondReport.ID+"/manifest", "application/json", nil)
	if err != nil {
		t.Fatalf("second manifest: %v", err)
	}
	var secondManifest review.Manifest
	if err := json.NewDecoder(secondManifestResp.Body).Decode(&secondManifest); err != nil {
		t.Fatalf("decode second manifest: %v", err)
	}
	secondManifestResp.Body.Close()

	rollbackBody := `{"locale":"zh-CN"}`
	rb, err := http.Post(ts.URL+"/api/manifests/"+secondManifest.ManifestID+"/rollback",
		"application/json", bytes.NewBufferString(rollbackBody))
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	defer rb.Body.Close()
	if rb.StatusCode != http.StatusCreated {
		t.Fatalf("rollback status = %d", rb.StatusCode)
	}

	page, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("page: %v", err)
	}
	defer page.Body.Close()
	if page.StatusCode != http.StatusOK {
		t.Fatalf("review page status = %d", page.StatusCode)
	}
}

func TestRejectsInvalidCandidate(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	resp, err := http.Post(ts.URL+"/api/reviews", "application/json",
		bytes.NewBufferString(`{"candidate":{"version":"","configs":[]}}`))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}
