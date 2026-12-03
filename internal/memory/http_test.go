package memory

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type testEnv struct {
	svc *Service
	srv *httptest.Server
	url string
}

func newHTTPTestEnv(t *testing.T, pilot bool) *testEnv {
	t.Helper()
	svc, _ := newTestService(t)
	if pilot {
		if err := SeedPilotScenario(svc); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer(NewServer(svc).Handler())
	t.Cleanup(srv.Close)
	return &testEnv{svc: svc, srv: srv, url: srv.URL}
}

func (e *testEnv) get(t *testing.T, path string) (int, map[string]any, []byte) {
	t.Helper()
	res, err := http.Get(e.url + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer res.Body.Close()
	raw := make([]byte, 0)
	buf := make([]byte, 4096)
	for {
		n, err := res.Body.Read(buf)
		raw = append(raw, buf[:n]...)
		if err != nil {
			break
		}
	}
	var data map[string]any
	_ = json.Unmarshal(raw, &data)
	return res.StatusCode, data, raw
}

func (e *testEnv) postJSON(t *testing.T, path string, body any) (int, map[string]any) {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	res, err := http.Post(e.url+path, "application/json", reader)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer res.Body.Close()
	var data map[string]any
	_ = json.NewDecoder(res.Body).Decode(&data)
	return res.StatusCode, data
}

func TestHTTPPagesAndHealth(t *testing.T) {
	e := newHTTPTestEnv(t, false)
	for path, marker := range map[string]string{
		"/":        "长期记忆库",
		"/migrate": "长期记忆迁移台",
		"/nope":    "404",
	} {
		res, err := http.Get(e.url + path)
		if err != nil {
			t.Fatal(err)
		}
		raw := make([]byte, 0)
		buf := make([]byte, 8192)
		for {
			n, err := res.Body.Read(buf)
			raw = append(raw, buf[:n]...)
			if err != nil {
				break
			}
		}
		res.Body.Close()
		if path == "/nope" {
			if res.StatusCode != http.StatusNotFound {
				t.Fatalf("%s status = %d want 404", path, res.StatusCode)
			}
			continue
		}
		if res.StatusCode != 200 || !strings.Contains(string(raw), marker) {
			t.Fatalf("%s status=%d marker %q missing", path, res.StatusCode, marker)
		}
	}
	status, health, _ := e.get(t, "/api/health")
	if status != 200 || health["status"] != "ok" {
		t.Fatalf("health = %d %v", status, health)
	}
}

func TestHTTPLegacyMockEndpoints(t *testing.T) {
	e := newHTTPTestEnv(t, false)
	status, data, _ := e.get(t, "/api/legacy/sessions")
	if status != 200 {
		t.Fatalf("sessions status %d", status)
	}
	sessions, ok := data["sessions"].([]any)
	if !ok || len(sessions) != 3 {
		t.Fatalf("sessions = %v", data["sessions"])
	}
	status, recData, _ := e.get(t, "/api/legacy/sessions/sess-old-2026-02/memories")
	if status != 200 {
		t.Fatalf("session memories status %d", status)
	}
	records, ok := recData["records"].([]any)
	if !ok || len(records) != 2 {
		t.Fatalf("records = %v", recData["records"])
	}
	first := records[0].(map[string]any)
	if first["memoryId"] != "LEG-003" || first["audience"] != "user" {
		t.Fatalf("first record = %v", first)
	}
}

func TestHTTPMigrationReviewRollbackExportImportFlow(t *testing.T) {
	e := newHTTPTestEnv(t, true)

	status, preview := e.postJSON(t, "/api/migrations/preview", nil)
	if status != 200 {
		t.Fatalf("preview status %d", status)
	}
	if int(preview["conflict_fields"].(float64)) != 3 || int(preview["skipped_deleted"].(float64)) != 1 {
		t.Fatalf("preview = %v", preview)
	}

	status, runData := e.postJSON(t, "/api/migrations", nil)
	if status != http.StatusCreated {
		t.Fatalf("run status %d body=%v", status, runData)
	}
	runID := runData["id"].(string)
	conflicts := runData["conflicts"].([]any)
	if len(conflicts) != 3 {
		t.Fatalf("run conflicts = %d", len(conflicts))
	}

	// Resolve every conflict through the API, mirroring the page buttons.
	for _, cAny := range conflicts {
		c := cAny.(map[string]any)
		cid := c["id"].(string)
		mid := c["memory_id"].(string)
		field := c["field"].(string)
		var body map[string]any
		switch {
		case mid == "mem_legacy_leg_002":
			body = map[string]any{"decision": "current", "note": "keep"}
		case field == "content":
			body = map[string]any{"decision": "candidate", "note": "snapshot text"}
		default:
			body = map[string]any{"decision": "custom", "value": "2028-01-01T00:00:00Z", "note": "extend"}
		}
		st, resolved := e.postJSON(t, "/api/migrations/"+runID+"/conflicts/"+cid+"/resolve", body)
		if st != 200 {
			t.Fatalf("resolve %s/%s status %d: %v", mid, field, st, resolved)
		}
	}

	// Second run + rollback through the API.
	_, run2 := e.postJSON(t, "/api/migrations", nil)
	run2ID := run2["id"].(string)
	st, rolled := e.postJSON(t, "/api/migrations/"+run2ID+"/rollback", nil)
	if st != 200 {
		t.Fatalf("rollback status %d: %v", st, rolled)
	}
	rb := rolled["rollback"].(map[string]any)
	if int(rb["restored_memories"].(float64)) != 7 || int(rb["restored_tombstones"].(float64)) != 1 {
		t.Fatalf("rollback counts = %v", rb)
	}

	// Archive listing exposes versioned files.
	status, arch, _ := e.get(t, "/api/archive-files")
	if status != 200 {
		t.Fatalf("archive-files status %d", status)
	}
	files := arch["files"].([]any)
	sawV2Conflict, sawV2Rollback := false, false
	for _, fAny := range files {
		f := fAny.(map[string]any)
		if f["kind"] == "conflict" && f["version"] == "v2" {
			sawV2Conflict = true
		}
		if f["kind"] == "rollback" && f["version"] == "v2" {
			sawV2Rollback = true
		}
	}
	if !sawV2Conflict || !sawV2Rollback {
		t.Fatalf("versioned archives not listed: %v", files)
	}

	// Export returns the package body directly.
	status, pkgAny, rawExport := e.get(t, "/api/memories/export")
	if status != 200 {
		t.Fatalf("export status %d", status)
	}
	if pkgAny["format"] != "lt-memory-export" {
		t.Fatalf("export body is not package: %v", pkgAny)
	}
	pkgMemories := pkgAny["memories"].([]any)
	if len(pkgMemories) != 7 {
		t.Fatalf("export memories = %d want 7", len(pkgMemories))
	}

	// Delete leg_004 via API, then re-import the pre-deletion package:
	// the cleared id must be blocked.
	delBody, _ := json.Marshal(map[string]string{"reason": "web delete", "source": "http-test"})
	req, _ := http.NewRequest("DELETE", e.url+"/api/memories/mem_legacy_leg_004", bytes.NewReader(delBody))
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("delete status %d", res.StatusCode)
	}

	st, report := e.postJSON(t, "/api/memories/import", json.RawMessage(rawExport))
	if st != 200 {
		t.Fatalf("import status %d: %v", st, report)
	}
	skipped := report["skipped_deleted"].([]any)
	if len(skipped) != 1 || skipped[0].(map[string]any)["memory_id"] != "mem_legacy_leg_004" {
		t.Fatalf("import must block leg_004, got %v", report["skipped_deleted"])
	}

	// Multipart upload path works too.
	var mp bytes.Buffer
	w := multipart.NewWriter(&mp)
	part, _ := w.CreateFormFile("file", "pkg.json")
	_, _ = part.Write(rawExport)
	w.Close()
	mreq, _ := http.NewRequest("POST", e.url+"/api/memories/import", &mp)
	mreq.Header.Set("Content-Type", w.FormDataContentType())
	mres, err := http.DefaultClient.Do(mreq)
	if err != nil {
		t.Fatal(err)
	}
	defer mres.Body.Close()
	var mreport map[string]any
	_ = json.NewDecoder(mres.Body).Decode(&mreport)
	if mres.StatusCode != 200 || len(mreport["skipped_deleted"].([]any)) != 1 {
		t.Fatalf("multipart import status=%d report=%v", mres.StatusCode, mreport)
	}

	// Error mapping.
	if st, _, _ := e.get(t, "/api/memories/mem_does_not_exist"); st != http.StatusNotFound {
		t.Fatalf("missing memory status = %d want 404", st)
	}
	st, bad := e.postJSON(t, "/api/memories/import", map[string]any{"format": "wrong"})
	if st != http.StatusBadRequest {
		t.Fatalf("bad package status = %d body=%v", st, bad)
	}
	st, _ = e.postJSON(t, "/api/migrations/"+run2ID+"/conflicts/"+run2["conflicts"].([]any)[0].(map[string]any)["id"].(string)+"/resolve",
		map[string]any{"decision": "current"})
	if st != http.StatusConflict {
		t.Fatalf("resolve on rolled-back run status = %d want 409", st)
	}
}
