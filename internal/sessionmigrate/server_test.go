package sessionmigrate

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newTestServer(t *testing.T) (*Server, *httptest.Server, *Service) {
	t.Helper()
	svc := newTestService(t)
	if _, err := svc.RunDemo(); err != nil {
		t.Fatalf("RunDemo: %v", err)
	}
	srv, err := NewServer(svc)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, ts, svc
}

func httpGet(t *testing.T, url string) (int, string, http.Header) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body), res.Header
}

func TestHTTPSHealthAndRecoveryAPI(t *testing.T) {
	_, ts, _ := newTestServer(t)

	status, body, headers := httpGet(t, ts.URL+"/healthz")
	if status != http.StatusOK || !strings.Contains(body, `"status": "ok"`) {
		t.Fatalf("healthz status=%d body=%s", status, body)
	}
	if !strings.Contains(headers.Get("Content-Type"), "application/json") {
		t.Fatalf("healthz content-type = %q", headers.Get("Content-Type"))
	}

	status, body, _ = httpGet(t, ts.URL+"/api/recovery")
	if status != http.StatusOK {
		t.Fatalf("recovery status=%d", status)
	}
	var report Report
	if err := json.Unmarshal([]byte(body), &report); err != nil {
		t.Fatalf("decode recovery: %v", err)
	}
	if report.Totals.Records != 3 || report.Totals.Succeeded != 1 || report.Totals.RolledBack != 2 {
		t.Fatalf("unexpected totals: %+v", report.Totals)
	}

	status, body, _ = httpGet(t, ts.URL+"/api/sessions")
	if status != 200 {
		t.Fatalf("sessions status=%d", status)
	}
	var sessions []SessionSummary
	if err := json.Unmarshal([]byte(body), &sessions); err != nil || len(sessions) != 3 {
		t.Fatalf("sessions decode: n=%d err=%v", len(sessions), err)
	}

	status, body, _ = httpGet(t, ts.URL+"/api/sessions/sess-demo-branch/legacy")
	if status != 200 {
		t.Fatalf("legacy status=%d body=%s", status, body)
	}
	if _, err := decodeStrictV1([]byte(body)); err != nil {
		t.Fatalf("legacy API projection not strict-v1 readable: %v", err)
	}

	status, _, _ = httpGet(t, ts.URL+"/api/sessions/missing/legacy")
	if status != http.StatusNotFound {
		t.Fatalf("missing legacy status = %d, want 404", status)
	}

	status, body, _ = httpGet(t, ts.URL+"/api/nope")
	if status != http.StatusNotFound || !strings.Contains(body, "unknown api route") {
		t.Fatalf("unknown api route status=%d body=%s", status, body)
	}

	status, _, _ = httpGet(t, ts.URL+"/api/migrations/mig-does-not-exist")
	if status != http.StatusNotFound {
		t.Fatalf("migration 404 status = %d", status)
	}
}

func TestHTTPSRecoveryPageRenders(t *testing.T) {
	_, ts, _ := newTestServer(t)
	status, body, headers := httpGet(t, ts.URL+"/")
	if status != http.StatusOK {
		t.Fatalf("page status=%d", status)
	}
	if !strings.Contains(headers.Get("Content-Type"), "text/html") {
		t.Fatalf("page content-type = %q", headers.Get("Content-Type"))
	}
	markers := []string{
		"会话状态升级 · 迁移与恢复页",
		"恢复页",
		`data-action="migrate"`,
		`data-action="rollback"`,
		"分支图保留校验",
		"未知字段与兼容性判定",
		"旧结构快照与回退点",
		"恢复接口",
		JudgeName,
		refBranchFingerprint,
		refManualFingerprint,
		"messages[2].role",
		"C03",
	}
	for _, marker := range markers {
		if !strings.Contains(body, marker) {
			t.Errorf("recovery page missing marker %q", marker)
		}
	}
	if strings.Contains(body, "{{") {
		t.Error("page contains unrendered template actions")
	}
}

func TestHTTPMigrateAndRollbackActions(t *testing.T) {
	_, ts, svc := newTestServer(t)

	post := func(path, payload string) (int, Record) {
		t.Helper()
		res, err := http.Post(ts.URL+path, "application/json", strings.NewReader(payload))
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		var rec Record
		_ = json.Unmarshal(raw, &rec)
		return res.StatusCode, rec
	}

	// The manual fixture ends v1 after the demo rollback; API migration succeeds.
	status, rec := post("/api/migrate", `{"session_id":"sess-demo-manual","trigger":"http-test"}`)
	if status != 200 || rec.Status != StatusSucceeded || rec.MigrationID == "" {
		t.Fatalf("api migrate manual: status=%d rec=%+v", status, rec)
	}

	// Rollback through the API restores the v1 snapshot.
	status, rolled := post("/api/rollback", `{"migration_id":"`+rec.MigrationID+`","reason":"http test rollback"}`)
	if status != 200 || rolled.Status != StatusRolledBack || rolled.FailStage != "manual_rollback" {
		t.Fatalf("api rollback: status=%d rec=%+v", status, rolled)
	}
	current, err := svc.Store.ReadBytes("sessions/sess-demo-manual.json")
	if err != nil {
		t.Fatal(err)
	}
	if sha256Hex(current) != rolled.SnapshotSHA256 {
		t.Fatal("API rollback did not restore snapshot bytes")
	}

	// The blocked fixture returns HTTP 200 with a rolled_back record.
	status, blocked := post("/api/migrate", `{"session_id":"sess-demo-rollback","trigger":"http-block"}`)
	if status != 200 || blocked.Status != StatusRolledBack || blocked.FailStage != "compatibility" {
		t.Fatalf("api blocked migrate: status=%d rec=%+v", status, blocked)
	}

	// Validation errors.
	status, _ = post("/api/migrate", `{}`)
	if status != 400 {
		t.Fatalf("empty migrate body status = %d, want 400", status)
	}
	status, _ = post("/api/rollback", `{"migration_id":"nope"}`)
	if status != 404 {
		t.Fatalf("rollback unknown status = %d, want 404", status)
	}
}
