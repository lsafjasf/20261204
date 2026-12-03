package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"embedding-migration/internal/corpus"
	"embedding-migration/internal/index"
	"embedding-migration/internal/migrate"
	"embedding-migration/internal/recall"
	"embedding-migration/internal/store"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newTestHandler(t *testing.T) http.Handler {
	t.Helper()
	svc, err := migrate.New(context.Background(), migrate.Config{
		DataDir: t.TempDir(), Ks: []int{1, 3, 5, 10}, Workers: 4,
	})
	if err != nil {
		t.Fatalf("migrate.New: %v", err)
	}
	srv := New(svc, PageHTML, discardLogger())
	return srv.Handler()
}

func doJSON(t *testing.T, h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealthPageAndNotFound(t *testing.T) {
	h := newTestHandler(t)
	rec := doJSON(t, h, "GET", "/api/health", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status": "ok"`) {
		t.Fatalf("health = %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "go1.") {
		t.Fatalf("health should report go version: %s", rec.Body.String())
	}

	req := httptest.NewRequest("GET", "/", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("page status=%d ct=%s", rec.Code, rec.Header().Get("Content-Type"))
	}
	if !strings.Contains(rec.Body.String(), "Embedding 模型迁移控制台") {
		t.Fatal("embedded page missing title")
	}
	if len(PageHTML) < 2000 {
		t.Fatalf("embedded page too small: %d bytes", len(PageHTML))
	}

	rec = doJSON(t, h, "GET", "/api/does-not-exist", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown api = %d; want 404", rec.Code)
	}
}

func TestSearchValidation(t *testing.T) {
	h := newTestHandler(t)
	rec := doJSON(t, h, "POST", "/api/search", map[string]string{"query": "x"})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "version is required") {
		t.Fatalf("missing version: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, "POST", "/api/search", map[string]string{"version": "v9", "query": "x"})
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "version_not_found") {
		t.Fatalf("unknown version: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, "GET", "/api/search?version=v1&q=HNSW%20%E5%89%AA%E6%9E%9D&k=3", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET search = %d %s", rec.Code, rec.Body.String())
	}
	var sr migrate.SearchResult
	if err := json.Unmarshal(rec.Body.Bytes(), &sr); err != nil {
		t.Fatal(err)
	}
	if sr.Version.VersionID != "v1" || len(sr.Hits) != 3 {
		t.Fatalf("GET search result wrong: %+v", sr.Version)
	}
}

func TestFullMigrationFlowOverHTTP(t *testing.T) {
	h := newTestHandler(t)

	rec := doJSON(t, h, "GET", "/api/migration/recall/latest", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("latest report before run = %d; want 404", rec.Code)
	}

	rec = doJSON(t, h, "POST", "/api/migration/compare", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("compare = %d %s", rec.Code, rec.Body.String())
	}
	var cmp migrate.CompareResult
	if err := json.Unmarshal(rec.Body.Bytes(), &cmp); err != nil {
		t.Fatal(err)
	}
	if cmp.Old.Dim != 256 || cmp.New.Dim != 768 || len(cmp.Distributions) != 2 {
		t.Fatalf("compare payload wrong: dims %d/%d dists=%d", cmp.Old.Dim, cmp.New.Dim, len(cmp.Distributions))
	}

	rec = doJSON(t, h, "POST", "/api/migration/recall", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("recall = %d %s", rec.Code, rec.Body.String())
	}
	var rep recall.Report
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if !rep.Gate.Pass {
		t.Fatalf("gate should pass on tuned mock: %s", rep.Gate.Message)
	}

	rec = doJSON(t, h, "POST", "/api/migration/rebuild", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("rebuild = %d %s", rec.Code, rec.Body.String())
	}
	var reb migrate.RebuildResult
	if err := json.Unmarshal(rec.Body.Bytes(), &reb); err != nil {
		t.Fatal(err)
	}
	if reb.ActiveVersion != "v2" || len(reb.Retained) != 1 {
		t.Fatalf("rebuild payload wrong: %+v", reb)
	}

	rec = doJSON(t, h, "GET", "/api/versions", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("versions = %d", rec.Code)
	}
	var versionsResp struct {
		Active string `json:"active_version"`
		Vers   []struct {
			VersionID string `json:"version_id"`
			Status    string `json:"status"`
		} `json:"versions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &versionsResp); err != nil {
		t.Fatal(err)
	}
	if versionsResp.Active != "v2" || len(versionsResp.Vers) != 2 {
		t.Fatalf("versions after rebuild: %+v", versionsResp)
	}

	// Strict isolation: query each version explicitly over HTTP.
	for _, v := range []string{"v1", "v2"} {
		rec = doJSON(t, h, "POST", "/api/search", map[string]any{
			"version": v, "query": "向量索引与召回对照", "k": 5,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("search %s = %d %s", v, rec.Code, rec.Body.String())
		}
		var sr migrate.SearchResult
		if err := json.Unmarshal(rec.Body.Bytes(), &sr); err != nil {
			t.Fatal(err)
		}
		if sr.Version.VersionID != v || len(sr.Hits) != 5 {
			t.Fatalf("search %s echoed wrong version/hits", v)
		}
	}

	rec = doJSON(t, h, "GET", "/api/mapping", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"v2"`) {
		t.Fatalf("mapping endpoint should expose v2 refs: %d", rec.Code)
	}

	// Rollback through the API.
	rec = doJSON(t, h, "POST", "/api/versions/activate", map[string]string{"version": "v1"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"active_version": "v1"`) {
		t.Fatalf("activate v1 = %d %s", rec.Code, rec.Body.String())
	}
}

func TestRebuildGateConflictReturns409(t *testing.T) {
	fake := &fakeService{rebuildErr: &migrate.GateFailedError{Report: &recall.Report{
		Gate: recall.Gate{Pass: false, Message: "recall@5 old=0.9 new=0.7；对照未通过，禁止重建"},
	}}}
	srv := New(fake, []byte("<html></html>"), discardLogger())
	rec := doJSON(t, srv.Handler(), "POST", "/api/migration/rebuild", nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("gate failure status = %d; want 409, body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Error  map[string]string `json:"error"`
		Report *recall.Report    `json:"report"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Error["code"] != "gate_failed" || resp.Report == nil || resp.Report.Gate.Pass {
		t.Fatalf("409 payload should carry gate_failed error and report: %+v", resp)
	}
}

type fakeService struct {
	rebuildErr error
}

func (f *fakeService) MappingPath() string                  { return "/tmp/fake-mapping.json" }
func (f *fakeService) Registry() *index.Registry            { return nil }
func (f *fakeService) ModelProfiles() []migrate.ProfileInfo { return nil }
func (f *fakeService) Corpus() *corpus.Corpus               { return nil }
func (f *fakeService) Mapping() *store.MappingFile          { return nil }
func (f *fakeService) State() migrate.State                 { return migrate.State{} }
func (f *fakeService) Compare(context.Context) (*migrate.CompareResult, error) {
	return nil, nil
}
func (f *fakeService) RunRecall(context.Context) (*recall.Report, error) {
	return nil, nil
}
func (f *fakeService) LastReport() *recall.Report { return nil }
func (f *fakeService) Rebuild(context.Context) (*migrate.RebuildResult, error) {
	return nil, f.rebuildErr
}
func (f *fakeService) Activate(context.Context, string) (*migrate.State, error) {
	return nil, nil
}
func (f *fakeService) Search(context.Context, string, string, int) (*migrate.SearchResult, error) {
	return nil, nil
}
