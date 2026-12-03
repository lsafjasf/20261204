package mockserver_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"hedge/internal/mockserver"
	"hedge/internal/schema"
)

func postChat(t *testing.T, baseURL string, req schema.Request) (*http.Response, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	body := `{"schema_version":"` + req.SchemaVersion +
		`","request_id":"` + req.RequestID +
		`","role":"` + string(req.Role) +
		`","admin_op":false,"prompt":"` + req.Prompt + `"}`
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v1/chat", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		t.Fatal(err)
	}
	return resp, cancel
}

func postChatWithCancel(t *testing.T, baseURL string, req schema.Request, after time.Duration) *http.Response {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(after, cancel)
	body := `{"schema_version":"` + req.SchemaVersion +
		`","request_id":"` + req.RequestID +
		`","role":"` + string(req.Role) +
		`","admin_op":false,"prompt":"` + req.Prompt + `"}`
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v1/chat", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		t.Logf("expected cancellation error: %v", err)
		return nil
	}
	return resp
}

func TestCanceledRequestStillRecordsResourceUsage(t *testing.T) {
	server := mockserver.New(mockserver.Config{Name: "primary", Latency: 300 * time.Millisecond})
	defer server.Close()

	req := schema.Request{
		SchemaVersion: schema.SchemaVersion,
		RequestID:     "req-cancel",
		Role:          schema.RoleStandard,
		Prompt:        "hi",
	}
	if resp := postChatWithCancel(t, server.URL(), req, 40*time.Millisecond); resp != nil {
		_ = resp.Body.Close()
	}

	page, err := mockserver.FetchResourcePage(context.Background(), server.URL(), "req-cancel")
	if err != nil {
		t.Fatalf("FetchResourcePage: %v", err)
	}
	if page.Total != 1 {
		t.Fatalf("expected 1 record, got %d", page.Total)
	}
	record := page.Records[0]
	if !record.Canceled || record.Usage.TotalTokens == 0 {
		t.Fatalf("canceled request must retain partial usage, got %+v", record)
	}
}

func TestPermissionDeniedReturns403(t *testing.T) {
	server := mockserver.New(mockserver.Config{Name: "primary", Latency: time.Millisecond, DenyAll: true})
	defer server.Close()

	req := schema.Request{
		SchemaVersion: schema.SchemaVersion,
		RequestID:     "req-deny",
		Role:          schema.RoleStandard,
		Prompt:        "hi",
	}
	resp, cancel := postChat(t, server.URL(), req)
	defer cancel()
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
	if len(server.Snapshot()) != 0 {
		t.Fatalf("rejected request must not consume resources, got %+v", server.Snapshot())
	}
}
