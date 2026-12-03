package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"compensation/internal/saga"
)

func seedPlan(t *testing.T, store *saga.Store) *saga.Plan {
	t.Helper()
	rt := saga.NewMockRuntime()
	steps, err := saga.BuildOrderScenario(rt, "ORD-WEB-1")
	if err != nil {
		t.Fatal(err)
	}
	exec := (&saga.Executor{Runtime: rt}).Run(steps)
	plan, err := (&saga.Planner{Policy: saga.NewMockPolicy()}).Build("web plan", exec)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(plan); err != nil {
		t.Fatal(err)
	}
	return plan
}

func newTestServer(t *testing.T) (*Server, *saga.Store) {
	t.Helper()
	store, err := saga.NewStore(filepath.Join(t.TempDir(), "plans"))
	if err != nil {
		t.Fatal(err)
	}
	srv, err := NewServer(store)
	if err != nil {
		t.Fatal(err)
	}
	return srv, store
}

func TestPagesRender(t *testing.T) {
	srv, store := newTestServer(t)
	plan := seedPlan(t, store)
	handler := srv.Routes()

	paths := []string{
		"/",
		"/irreversible",
		"/plans/" + plan.ID,
		"/plans/" + plan.ID + "/manual",
		"/plans/" + plan.ID + "/json",
	}
	for _, path := range paths {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s -> %d", path, rec.Code)
		}
	}

	// The irreversible aggregate page must show the email/shipper steps.
	req := httptest.NewRequest(http.MethodGet, "/irreversible", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	body := rec.Body.String()
	if !strings.Contains(body, "send_email") || !strings.Contains(body, "dispatch_shipper") {
		t.Fatal("irreversible page missing expected tools")
	}
}

func TestManualUpdatePostPersists(t *testing.T) {
	srv, store := newTestServer(t)
	plan := seedPlan(t, store)

	form := url.Values{}
	form.Set("status", "resolved")
	form.Set("note", "已电话联系客户并关闭工单")
	req := httptest.NewRequest(http.MethodPost,
		"/plans/"+plan.ID+"/manual/step-3", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST status = %d, want 303", rec.Code)
	}

	reloaded, err := store.Get(plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range reloaded.ManualItems {
		if item.StepID == "step-3" {
			if item.Status != "resolved" || !strings.Contains(item.ResolvedNote, "工单") {
				t.Fatalf("update not persisted: %+v", item)
			}
			return
		}
	}
	t.Fatal("step-3 not found after POST")
}
