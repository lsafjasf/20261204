package memoryscope

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHTTPEndpoints(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	svc, _ := newTestService(t, now)
	server := httptest.NewServer(NewHTTPServer(svc, svc).Handler())
	defer server.Close()

	ctx := t.Context()
	c := baseCandidate(ScopeTaskFact, time.Hour)
	c.ProjectID = "proj-b"
	if _, err := svc.WriteMemory(ctx, c); err != nil {
		t.Fatalf("WriteMemory: %v", err)
	}

	// 未授权的跨项目召回应返回 403。
	body := `{"caller_project":"proj-a","target_project":"proj-b"}`
	resp, err := http.Post(server.URL+"/recall", "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("want 403, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	// 面板通过 PanelReader 接口读取，应包含该记忆且状态为 active。
	resp, err = http.Get(server.URL + "/panel")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("panel status = %d", resp.StatusCode)
	}
	var snapshot PanelSnapshot
	if err := json.NewDecoder(resp.Body).Decode(&snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Counts.Total != 1 || snapshot.Counts.Active != 1 {
		t.Fatalf("unexpected panel counts: %+v", snapshot.Counts)
	}

	// 同项目召回应返回 200 和一条记忆。
	body = `{"caller_project":"proj-b"}`
	resp, err = http.Post(server.URL+"/recall", "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	var recalled struct {
		Memories []Memory `json:"memories"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&recalled); err != nil {
		t.Fatal(err)
	}
	if len(recalled.Memories) != 1 {
		t.Fatalf("want 1 memory, got %d", len(recalled.Memories))
	}
}
