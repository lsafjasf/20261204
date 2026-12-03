package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"takeover/internal/control"
	"takeover/internal/domain"
)

func newTestServer(t *testing.T) (*httptest.Server, *control.Service) {
	t.Helper()
	svc, err := control.NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return httptest.NewServer(New(svc).Handler()), svc
}

func do(t *testing.T, method, url, role, id string, body any) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if role != "" {
		req.Header.Set("X-Actor-Role", role)
	}
	if id != "" {
		req.Header.Set("X-Actor-Id", id)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("http do: %v", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	if len(data) > 0 {
		_ = json.Unmarshal(data, &out)
	}
	return resp.StatusCode, out
}

func TestFullTakeoverFlowOverHTTP(t *testing.T) {
	server, _ := newTestServer(t)
	defer server.Close()

	// Health.
	if status, body := do(t, http.MethodGet, server.URL+"/healthz", "", "", nil); status != http.StatusOK || body["status"] != "ok" {
		t.Fatalf("health = %d %v", status, body)
	}

	// Model creates a session.
	status, body := do(t, http.MethodPost, server.URL+"/api/sessions", control.RoleModel, "model-1", nil)
	if status != http.StatusCreated {
		t.Fatalf("create session = %d %v", status, body)
	}
	sessionID := body["id"].(string)

	// Human takes over.
	status, body = do(t, http.MethodPost, server.URL+"/api/sessions/"+sessionID+"/takeover",
		control.RoleHuman, "operator-1", map[string]string{"reason": "manual gate"})
	if status != http.StatusOK {
		t.Fatalf("takeover = %d %v", status, body)
	}
	ctx := body["context"].(map[string]any)
	if ctx["currentGoal"] == nil || len(ctx["pendingApprovals"].([]any)) != 2 {
		t.Fatalf("takeover context incomplete: %v", ctx)
	}

	// Model side effect is blocked -> 409.
	status, body = do(t, http.MethodPost, server.URL+"/api/sessions/"+sessionID+"/side-effects",
		control.RoleModel, "model-1", map[string]string{"name": "drop-table"})
	if status != http.StatusConflict {
		t.Fatalf("blocked side effect = %d %v", status, body)
	}
	if body["allowed"].(bool) {
		t.Fatal("expected allowed=false")
	}

	// Returning with pending approvals fails re-validation -> 409.
	status, body = do(t, http.MethodPost, server.URL+"/api/sessions/"+sessionID+"/return",
		control.RoleHuman, "operator-1", nil)
	if status != http.StatusConflict {
		t.Fatalf("return with pending = %d %v", status, body)
	}

	// Approve every pending step via the context listing.
	approvals := ctx["pendingApprovals"].([]any)
	for _, item := range approvals {
		step := item.(map[string]any)
		approvalID := step["id"].(string)
		if st, b := do(t, http.MethodPost, server.URL+"/api/approvals/"+approvalID+"/decision",
			control.RoleHuman, "operator-1", map[string]any{"approve": true, "comment": "lgtm"}); st != http.StatusOK {
			t.Fatalf("decision = %d %v", st, b)
		}
	}

	// Now return succeeds.
	status, body = do(t, http.MethodPost, server.URL+"/api/sessions/"+sessionID+"/return",
		control.RoleHuman, "operator-1", map[string]string{"reason": "all clear"})
	if status != http.StatusOK {
		t.Fatalf("return = %d %v", status, body)
	}
	report := body["report"].(map[string]any)
	if report["status"] != string(domain.RevalidationPassed) {
		t.Fatalf("report = %v", report)
	}

	// Search handover records, newest first.
	status, body = do(t, http.MethodGet, server.URL+"/api/handovers?kind=takeover",
		control.RoleHuman, "operator-1", nil)
	if status != http.StatusOK || int(body["count"].(float64)) != 1 {
		t.Fatalf("search = %d %v", status, body)
	}
	records := body["records"].([]any)
	first := records[0].(map[string]any)
	if first["at"] == nil {
		t.Fatal("handover record must expose takeover timestamp")
	}
}

func TestRejectsUnknownRole(t *testing.T) {
	server, _ := newTestServer(t)
	defer server.Close()
	status, body := do(t, http.MethodPost, server.URL+"/api/sessions", "guest", "g1", nil)
	if status != http.StatusBadRequest {
		t.Fatalf("unknown role = %d %v", status, body)
	}
}
