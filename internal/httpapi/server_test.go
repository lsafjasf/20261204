package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lsafjasf/20261204/licenseaudit/internal/audit"
	"github.com/lsafjasf/20261204/licenseaudit/internal/httpapi"
	"github.com/lsafjasf/20261204/licenseaudit/internal/mock"
	"github.com/lsafjasf/20261204/licenseaudit/internal/seed"
	"github.com/lsafjasf/20261204/licenseaudit/internal/store"
)

func newAPIServer(t *testing.T) (*httptest.Server, *mock.Server) {
	t.Helper()
	root := t.TempDir()
	if _, err := seed.Write(root); err != nil {
		t.Fatal(err)
	}
	st := store.New(root)
	mockSrv, err := mock.StartFile(st.MockFixturePath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mockSrv.Close)
	client := mock.NewClient(mockSrv.URL())
	svc := audit.New(st, client, client)

	webDir, err := filepath.Abs("../../cmd/license-audit/web")
	if err != nil {
		t.Fatal(err)
	}
	handler := httpapi.New(svc, st, os.DirFS(webDir), mockSrv.URL())
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv, mockSrv
}

func doJSON(t *testing.T, method, url string, body any) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var decoded map[string]any
	_ = json.Unmarshal(raw, &decoded)
	return resp.StatusCode, decoded
}

func TestAPIEndToEnd(t *testing.T) {
	srv, _ := newAPIServer(t)
	base := srv.URL

	resp, err := http.Get(base + "/api/healthz")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz status %d", resp.StatusCode)
	}
	resp.Body.Close()

	// Embedded console is served at /.
	indexResp, err := http.Get(base + "/")
	if err != nil {
		t.Fatal(err)
	}
	indexBody, _ := io.ReadAll(indexResp.Body)
	indexResp.Body.Close()
	if indexResp.StatusCode != http.StatusOK || !strings.Contains(string(indexBody), "知识引用许可审计台") {
		t.Fatalf("console index not served: status=%d", indexResp.StatusCode)
	}

	// License page is read through the mock interface.
	status, page := doJSON(t, http.MethodGet, base+"/api/sources/src-paid-report/license-page", nil)
	if status != http.StatusOK {
		t.Fatalf("license page status %d body=%v", status, page)
	}
	body, _ := page["body"].(string)
	if !strings.Contains(body, "允许用途") || page["sha256"] == nil {
		t.Fatalf("license page payload incomplete: %v", page)
	}

	// Run audit with the fixed reference time.
	status, run := doJSON(t, http.MethodPost, base+"/api/audit/run", map[string]string{"at": "2026-12-04T02:00:00Z"})
	if status != http.StatusOK {
		t.Fatalf("audit run status %d: %v", status, run)
	}
	report, _ := run["report"].(map[string]any)
	summary, _ := report["summary"].(map[string]any)
	if int(summary["conflict"].(float64)) != 6 || int(summary["compliant"].(float64)) != 2 {
		t.Fatalf("unexpected summary: %v", summary)
	}

	// Batch resolution over HTTP.
	status, resolved := doJSON(t, http.MethodPost, base+"/api/conflicts/resolve-all", map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("resolve-all status %d: %v", status, resolved)
	}
	replaced, _ := resolved["replaced"].([]any)
	blocked, _ := resolved["blocked"].([]any)
	if len(replaced) != 4 || len(blocked) != 2 {
		t.Fatalf("resolve-all counts replaced=%d blocked=%d", len(replaced), len(blocked))
	}

	// Create a JSON export and download the artifact.
	status, exported := doJSON(t, http.MethodPost, base+"/api/exports", map[string]string{
		"format": "json", "at": "2026-12-04T02:00:00Z",
	})
	if status != http.StatusOK {
		t.Fatalf("export status %d: %v", status, exported)
	}
	rec, _ := exported["record"].(map[string]any)
	exportID, _ := rec["id"].(string)
	if exportID == "" || rec["status"] != "completed" {
		t.Fatalf("bad export record: %v", rec)
	}
	dl, err := http.Get(base + "/api/exports/" + exportID + "/download")
	if err != nil {
		t.Fatal(err)
	}
	dlBody, _ := io.ReadAll(dl.Body)
	dl.Body.Close()
	if dl.StatusCode != http.StatusOK || !strings.HasPrefix(strings.TrimSpace(string(dlBody)), "{") {
		t.Fatalf("download status=%d len=%d", dl.StatusCode, len(dlBody))
	}
	if ct := dl.Header.Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("unexpected content type %q", ct)
	}

	// Unknown conflict returns 404 via the API.
	status, errBody := doJSON(t, http.MethodPost, base+"/api/conflicts/CF-9999/resolve",
		map[string]string{"action": "close"})
	if status != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown conflict, got %d (%v)", status, errBody)
	}
}
