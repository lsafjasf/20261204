package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"promptgate/internal/model"
	"promptgate/internal/store"
)

func testServer(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	seeds, err := store.SeedTemplates()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.LoadOrSeed(seeds); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(New(st).Handler())
	t.Cleanup(srv.Close)
	return srv, st
}

func doJSON(t *testing.T, method, url string, body any, out any) int {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, url, &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if out != nil {
		if err := json.NewDecoder(res.Body).Decode(out); err != nil {
			t.Fatalf("%s %s decode: %v", method, url, err)
		}
	}
	return res.StatusCode
}

func TestPublishReadBackAndRenameOverHTTP(t *testing.T) {
	srv, st := testServer(t)
	var listed struct {
		Templates []model.Template `json:"templates"`
	}
	if code := doJSON(t, "GET", srv.URL+"/api/templates", nil, &listed); code != 200 || len(listed.Templates) != 2 {
		t.Fatalf("list templates code=%d len=%d", code, len(listed.Templates))
	}

	var published struct {
		Release     model.Release `json:"release"`
		ReleaseFile string        `json:"releaseFile"`
	}
	if code := doJSON(t, "POST", srv.URL+"/api/templates/support-reply/publish", map[string]any{}, &published); code != 201 {
		t.Fatalf("publish code=%d", code)
	}
	if published.ReleaseFile != "templates/support-reply/releases/v1.3.0.json" {
		t.Fatalf("releaseFile = %q", published.ReleaseFile)
	}
	if _, err := os.Stat(filepath.Join(st.Dir(), published.ReleaseFile)); err != nil {
		t.Fatalf("release json missing: %v", err)
	}

	var readback struct {
		Release model.Release `json:"release"`
	}
	if code := doJSON(t, "GET", srv.URL+"/api/templates/support-reply/releases/v1.3.0", nil, &readback); code != 200 {
		t.Fatalf("readback code=%d", code)
	}
	if len(readback.Release.Usage) == 0 || len(readback.Release.Checks) != 5 {
		t.Fatalf("readback snapshot incomplete: %+v", readback.Release)
	}

	var renamed struct {
		Template      model.Template  `json:"template"`
		Migration     model.Migration `json:"migration"`
		MigrationFile string          `json:"migrationFile"`
	}
	if code := doJSON(t, "POST", srv.URL+"/api/templates/release-notes/rename",
		map[string]string{"oldName": "audience", "newName": "reader", "version": "v2.1.0"}, &renamed); code != 200 {
		t.Fatalf("rename code=%d", code)
	}
	if renamed.Migration.Mapping["audience"] != "reader" || len(renamed.Migration.OldInputs) != 2 {
		t.Fatalf("migration payload = %+v", renamed.Migration)
	}
	if _, err := os.Stat(filepath.Join(st.Dir(), renamed.MigrationFile)); err != nil {
		t.Fatalf("migration json missing: %v", err)
	}
}

func TestMockAndPublishBlockingOverHTTP(t *testing.T) {
	srv, _ := testServer(t)
	var mocked struct {
		Scenario string         `json:"scenario"`
		Analysis model.Analysis `json:"analysis"`
	}
	if code := doJSON(t, "POST", srv.URL+"/api/templates/support-reply/mock",
		map[string]string{"scenario": "stale_example"}, &mocked); code != 200 {
		t.Fatalf("mock code=%d", code)
	}
	if mocked.Analysis.OK {
		t.Fatal("stale_example mock should fail")
	}

	draft, _ := storeSeedDraft(t, srv.URL)
	draft.Body += "\n{{ghost}}"
	var blocked struct {
		Error    string         `json:"error"`
		Analysis model.Analysis `json:"analysis"`
	}
	if code := doJSON(t, "POST", srv.URL+"/api/templates/support-reply/publish",
		map[string]any{"template": draft}, &blocked); code != http.StatusConflict {
		t.Fatalf("blocked publish code=%d", code)
	}
	if blocked.Analysis.OK {
		t.Fatal("blocked publish returned ok analysis")
	}
}

func storeSeedDraft(t *testing.T, base string) (model.Template, model.Analysis) {
	t.Helper()
	var out struct {
		Template model.Template `json:"template"`
		Analysis model.Analysis `json:"analysis"`
	}
	if code := doJSON(t, "GET", base+"/api/templates/support-reply", nil, &out); code != 200 {
		t.Fatalf("get template code=%d", code)
	}
	return out.Template, out.Analysis
}
