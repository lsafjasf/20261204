package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"longtask/internal/lease"
	"longtask/internal/store"
	"longtask/internal/task"
)

type testEnv struct {
	server *Server
	leases *lease.Manager
	tasks  *task.Service
	now    *time.Time
}

func setup(t *testing.T) testEnv {
	t.Helper()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	now := time.Unix(1_700_000_000, 0)
	env := testEnv{now: &now}
	clock := func() time.Time { return now }
	lm := lease.NewManager(s).WithClock(clock)
	ts := task.NewService(s, lm).WithClock(clock)
	env.server = &Server{Tasks: ts, Leases: lm}
	env.leases = lm
	env.tasks = ts
	return env
}

func TestStatusPageJSONAndHTML(t *testing.T) {
	env := setup(t)
	if _, err := env.tasks.Create("job", []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	g, err := env.leases.Acquire("job", "A", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.tasks.StartStep("job", "A", g.FencingToken, 0); err != nil {
		t.Fatal(err)
	}

	handler := env.server.Handler()

	req := httptest.NewRequest(http.MethodGet, "/tasks/job", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("json status code=%d type=%s", rec.Code, rec.Header().Get("Content-Type"))
	}
	var view TaskView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.Task == nil || view.Task.Steps[0].State != task.StepRunning {
		t.Fatalf("unexpected view: %+v", view.Task)
	}

	reqHTML := httptest.NewRequest(http.MethodGet, "/tasks/job", nil)
	reqHTML.Header.Set("Accept", "text/html")
	recHTML := httptest.NewRecorder()
	handler.ServeHTTP(recHTML, reqHTML)
	if recHTML.Code != http.StatusOK || !strings.Contains(recHTML.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("html status code=%d type=%s", recHTML.Code, recHTML.Header().Get("Content-Type"))
	}
	if !strings.Contains(recHTML.Body.String(), "Task <code>job</code>") {
		t.Fatalf("html body missing task heading: %s", recHTML.Body.String())
	}
}

func TestCancelEndpointAndTakeoverListing(t *testing.T) {
	env := setup(t)
	if _, err := env.tasks.Create("job", []string{"a", "b", "c"}); err != nil {
		t.Fatal(err)
	}
	g, err := env.leases.Acquire("job", "A", 10*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.tasks.StartStep("job", "A", g.FencingToken, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := env.tasks.FinishStep("job", "A", g.FencingToken, 0, nil); err != nil {
		t.Fatal(err)
	}

	// Expire and take over so a takeover record exists, then read it back.
	*env.now = env.now.Add(time.Second)
	if _, err := env.leases.Acquire("job", "B", time.Hour); err != nil {
		t.Fatal(err)
	}
	handler := env.server.Handler()
	recTO := httptest.NewRecorder()
	handler.ServeHTTP(recTO, httptest.NewRequest(http.MethodGet, "/tasks/job/takeovers", nil))
	if recTO.Code != http.StatusOK || !strings.Contains(recTO.Body.String(), `"to_executor": "B"`) {
		t.Fatalf("takeovers body=%s", recTO.Body.String())
	}

	req := httptest.NewRequest(http.MethodPost, "/tasks/job/cancel", strings.NewReader(`{"reason":"stop"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel code=%d body=%s", rec.Code, rec.Body.String())
	}
	var ack map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &ack); err != nil {
		t.Fatal(err)
	}
	if ack["status"] != string(task.StatusCanceled) {
		t.Fatalf("ack=%v", ack)
	}

	doc, err := env.tasks.Get("job")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Steps[1].State != task.StepCanceled || doc.Steps[2].State != task.StepCanceled {
		t.Fatalf("pending steps not canceled: %+v", doc.Steps)
	}
}

func TestLeaseAndListEndpoints(t *testing.T) {
	env := setup(t)
	if _, err := env.tasks.Create("job", []string{"a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.leases.Acquire("job", "A", time.Hour); err != nil {
		t.Fatal(err)
	}
	handler := env.server.Handler()

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tasks", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "job") {
		t.Fatalf("list body=%s", rec.Body.String())
	}

	recLease := httptest.NewRecorder()
	handler.ServeHTTP(recLease, httptest.NewRequest(http.MethodGet, "/tasks/job/lease", nil))
	if recLease.Code != http.StatusOK || !strings.Contains(recLease.Body.String(), `"executor_id": "A"`) {
		t.Fatalf("lease body=%s", recLease.Body.String())
	}

	recMissing := httptest.NewRecorder()
	handler.ServeHTTP(recMissing, httptest.NewRequest(http.MethodGet, "/tasks/nope", nil))
	if recMissing.Code != http.StatusNotFound {
		t.Fatalf("missing code=%d", recMissing.Code)
	}
}
