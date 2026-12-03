package web_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"handover/internal/domain"
	"handover/internal/handover"
	"handover/internal/web"
)

func newTestApp(t *testing.T) (*web.Application, http.Handler, string) {
	t.Helper()
	dataDir := t.TempDir()
	artifactDir := t.TempDir()
	svc, err := handover.NewService(dataDir, handover.WithUID("4-0060"))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	if err := svc.SeedDemoIfEmpty(); err != nil {
		t.Fatalf("Seed: %v", err)
	}
	app, err := web.NewApplication(svc, artifactDir)
	if err != nil {
		t.Fatalf("NewApplication: %v", err)
	}
	return app, app.Handler(), artifactDir
}

func seededPackageID(t *testing.T, h http.Handler) string {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/packages", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list packages status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Packages []domain.HandoverPackage `json:"packages"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode packages: %v", err)
	}
	if len(resp.Packages) != 1 {
		t.Fatalf("want 1 package, got %d", len(resp.Packages))
	}
	return resp.Packages[0].ID
}

func TestIndexAndHandoverPageRenderRequirementCopy(t *testing.T) {
	_, h, _ := newTestApp(t)
	pkgID := seededPackageID(t, h)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("index status=%d", rec.Code)
	}
	indexHTML := rec.Body.String()
	for _, want := range []string{"跨会话交接包服务", "handover-page.json", "目标", "记忆", "检查点"} {
		if !strings.Contains(indexHTML, want) {
			t.Errorf("index page missing %q", want)
		}
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/handover/"+pkgID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("handover page status=%d body=%s", rec.Code, rec.Body.String())
	}
	page := rec.Body.String()
	for _, want := range []string{
		"权限快照", "重新确认", "版本差异", "只读", "本地 mock",
		"ack-version", "btn-confirm", "btn-version-check", "handover-page.json", "逐条目恢复裁决",
		"relay-coder-model", "0.167.2", "0.168.3",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("handover page missing %q", want)
		}
	}
}

func TestStaticAssetsAndHealth(t *testing.T) {
	_, h, _ := newTestApp(t)
	for _, path := range []string{"/static/style.css", "/static/app.js", "/healthz"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s status=%d", path, rec.Code)
		}
	}
}

func TestHTTPConfirmGateThenRestoreAndReadOnly(t *testing.T) {
	_, h, _ := newTestApp(t)
	pkgID := seededPackageID(t, h)

	// Read-only source session rejects writes with 409.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/sessions/sess-demo-0001/goals",
		strings.NewReader(`{"title":"迟到的目标"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Actor-Role", "source")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("readonly add goal status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Confirm without version ack -> 409 with versionDiff payload.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/packages/"+pkgID+"/confirm",
		strings.NewReader(`{"receiverId":"recv-http","acknowledge":true}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Actor-Role", "receiver")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("confirm without ack status=%d", rec.Code)
	}
	var gate map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &gate); err != nil {
		t.Fatalf("gate body json: %v", err)
	}
	if gate["code"] != "version_reconfirm_required" || gate["versionDiff"] == nil {
		t.Fatalf("gate payload wrong: %v", gate)
	}

	// Confirm with both acknowledgements -> 200.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/packages/"+pkgID+"/confirm",
		strings.NewReader(`{"receiverId":"recv-http","acknowledge":true,"acknowledgeVersionChanges":true,"note":"ok"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Actor-Role", "receiver")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm with ack status=%d body=%s", rec.Code, rec.Body.String())
	}

	// After confirmation the page exposes the restore action.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/handover/"+pkgID, nil))
	if !strings.Contains(rec.Body.String(), "btn-restore") {
		t.Fatal("confirmed page should render the restore button")
	}

	// Restore -> report with 19 allowed / 4 denied.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/packages/"+pkgID+"/restore",
		strings.NewReader(`{"receiverId":"recv-http"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Actor-Role", "receiver")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("restore status=%d body=%s", rec.Code, rec.Body.String())
	}
	var report domain.RestoreReport
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("restore json: %v", err)
	}
	if report.AllowedCount != 19 || report.DeniedCount != 4 {
		t.Fatalf("restore counts=%d/%d", report.AllowedCount, report.DeniedCount)
	}

	// Page now reflects restored state.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/handover/"+pkgID, nil))
	if !strings.Contains(rec.Body.String(), "已恢复到新会话") {
		t.Fatal("restored page should show restored banner")
	}
}

func TestDiagnosticsExportWritesResultFiles(t *testing.T) {
	app, h, artifactDir := newTestApp(t)
	pkgID := seededPackageID(t, h)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/diagnostics/export",
		strings.NewReader(`{"packageId":"`+pkgID+`"}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("export status=%d body=%s", rec.Code, rec.Body.String())
	}

	jsonPath := filepath.Join(artifactDir, "handover-page.json")
	htmlPath := filepath.Join(artifactDir, "handover-page.html")
	if _, err := os.Stat(jsonPath); err != nil {
		t.Fatalf("handover-page.json missing: %v", err)
	}
	if _, err := os.Stat(htmlPath); err != nil {
		t.Fatalf("handover-page.html missing: %v", err)
	}
	raw, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatal(err)
	}
	var envelope map[string]any
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatalf("export json invalid: %v", err)
	}
	if envelope["kind"] != "handover-page-data-result" {
		t.Fatalf("unexpected export kind: %v", envelope["kind"])
	}
	if _, ok := envelope["diagnostics"]; !ok {
		t.Fatal("export must retain diagnostics")
	}
	if _, ok := envelope["page"]; !ok {
		t.Fatal("export must contain the handover page view model")
	}
	html, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), "跨会话交接页") || !strings.Contains(string(html), "权限快照") {
		t.Fatal("exported HTML snapshot lacks page content")
	}

	// Application-level export of latest also works.
	if _, err := app.ExportLatest(); err != nil {
		t.Fatalf("ExportLatest: %v", err)
	}
}

func TestUnknownPackageReturns404(t *testing.T) {
	_, h, _ := newTestApp(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/packages/pkg_nope", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status=%d want 404", rec.Code)
	}
}
