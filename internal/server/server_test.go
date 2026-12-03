package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"text/template"

	"tool-discovery/internal/mockreplay"
	"tool-discovery/internal/plan"
	"tool-discovery/internal/registry"
	"tool-discovery/web"
)

func newTestServer(t *testing.T, mutateRegistry func(*registry.Registry)) (*Server, string) {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..")

	reg, err := registry.Load(filepath.Join(root, "data", "registry.json"))
	if err != nil {
		t.Fatalf("load registry: %v", err)
	}
	if mutateRegistry != nil {
		mutateRegistry(reg)
	}
	tmpl, err := template.New("").Funcs(template.FuncMap{
		"join": strings.Join,
	}).ParseFS(web.TemplatesFS, "templates/*.html")
	if err != nil {
		t.Fatalf("templates: %v", err)
	}
	replayer := mockreplay.New(root)
	planDir := t.TempDir()
	return New(reg, replayer, planDir, tmpl, slog.New(slog.NewTextHandler(io.Discard, nil))), root
}

func TestDiscoverEndpointReturnsConflictGroup(t *testing.T) {
	srv, _ := newTestServer(t, nil)
	handler := srv.Routes()

	req := httptest.NewRequest(http.MethodGet, "/api/discover?q=weather+forecast", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var report discoveryReport
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(report.ConflictGroups) != 1 {
		t.Fatalf("expected 1 conflict group, got %d", len(report.ConflictGroups))
	}
}

func TestReplayEndpointIsLocalOnly(t *testing.T) {
	srv, _ := newTestServer(t, nil)
	handler := srv.Routes()

	req := httptest.NewRequest(http.MethodGet,
		"/api/replay?toolId=weather-skyline&capability=weather.forecast", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"replayed":true`) {
		t.Fatalf("expected replayed recording, got %s", rec.Body.String())
	}
}

func TestPlanLifecycleAndInvalidationReadback(t *testing.T) {
	var srv *Server
	srv, _ = newTestServer(t, nil)
	handler := srv.Routes()

	body := bytes.NewBufferString(`{
	  "taskId":"task-9",
	  "intentText":"weather forecast",
	  "picks":[{"toolId":"weather-skyline","capability":"weather.forecast"}]
	}`)
	req := httptest.NewRequest(http.MethodPost, "/api/plans", body)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body = %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Plan plan.PendingPlan `json:"plan"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode plan: %v", err)
	}
	if created.Plan.Executed || !created.Plan.ReplayOnly {
		t.Fatal("new plan must be replay-only and unexecuted")
	}

	readbackReq := httptest.NewRequest(http.MethodGet, "/api/plans?id="+created.Plan.PlanID, nil)
	readbackRec := httptest.NewRecorder()
	handler.ServeHTTP(readbackRec, readbackReq)
	if readbackRec.Code != http.StatusOK {
		t.Fatalf("readback status = %d", readbackRec.Code)
	}
	var valid plan.Readback
	if err := json.Unmarshal(readbackRec.Body.Bytes(), &valid); err != nil {
		t.Fatalf("decode readback: %v", err)
	}
	if !valid.Valid {
		t.Fatalf("fresh plan readback must be valid: %v", valid.Reasons)
	}

	srv.Registry.Tools[0].Version = "9.9.9"
	staleRec := httptest.NewRecorder()
	handler.ServeHTTP(staleRec, httptest.NewRequest(http.MethodGet,
		"/api/plans?id="+created.Plan.PlanID, nil))
	var stale plan.Readback
	if err := json.Unmarshal(staleRec.Body.Bytes(), &stale); err != nil {
		t.Fatalf("decode stale readback: %v", err)
	}
	if stale.Valid {
		t.Fatal("version bump must invalidate the recommendation")
	}
}

func TestDiscoverPageRenders(t *testing.T) {
	srv, _ := newTestServer(t, nil)
	req := httptest.NewRequest(http.MethodGet, "/?q=weather", nil)
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("page status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "工具发现页") {
		t.Fatal("page did not render expected title")
	}
}

type discoveryReport struct {
	ConflictGroups []struct {
		Capability string `json:"capability"`
	} `json:"conflictGroups"`
}
