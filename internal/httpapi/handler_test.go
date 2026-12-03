package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/lsafjasf/20261204/retrieval/internal/engine"
	"github.com/lsafjasf/20261204/retrieval/internal/mock"
	"github.com/lsafjasf/20261204/retrieval/internal/store"
)

func setupServer(t *testing.T, gapKeywords ...string) *httptest.Server {
	t.Helper()
	archive, err := store.New(filepath.Join(t.TempDir(), "archive"))
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	mockService := mock.New(gapKeywords...)
	mockServer := mock.NewHTTPServer(mockService)
	t.Cleanup(mockServer.Close)

	eng := engine.New(archive, mockService, mock.NewHTTPClient(mockServer.URL))
	mux := http.NewServeMux()
	New(eng).Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func postJSON(t *testing.T, url string, body any) (*http.Response, map[string]any) {
	t.Helper()
	data, _ := json.Marshal(body)
	resp, err := http.Post(url, "application/json", bytes.NewReader(data))
	if err != nil {
		t.Fatalf("post %s: %v", url, err)
	}
	defer resp.Body.Close()
	var decoded map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&decoded)
	return resp, decoded
}

func TestEndToEndLifecycle(t *testing.T) {
	server := setupServer(t)

	resp, runMap := postJSON(t, server.URL+"/runs", map[string]string{
		"id":       "run-e2e",
		"question": "如何评估城市内涝风险?",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create status = %d", resp.StatusCode)
	}
	if _, ok := runMap["subs"]; !ok {
		t.Fatal("create response missing DAG")
	}

	resp, runMap = postJSON(t, server.URL+"/runs/run-e2e/execute", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("execute status = %d", resp.StatusCode)
	}
	subs := runMap["subs"].(map[string]any)
	for _, id := range []string{"S1", "S2", "S3", "S4"} {
		if subs[id].(map[string]any)["status"] != "done" {
			t.Fatalf("%s not done after execute", id)
		}
	}

	// Read back the first archived page, then page forward.
	hopsResp, err := http.Get(server.URL + "/runs/run-e2e/subs/S1/hops")
	if err != nil {
		t.Fatalf("hops: %v", err)
	}
	var hops []map[string]any
	_ = json.NewDecoder(hopsResp.Body).Decode(&hops)
	hopsResp.Body.Close()
	if len(hops) != 1 {
		t.Fatalf("initial archived hops = %d, want 1", len(hops))
	}

	nextCursor, _ := hops[0]["page"].(map[string]any)["nextCursor"].(string)
	resp, pageMap := postJSON(t, server.URL+"/runs/run-e2e/subs/S1/pages", map[string]string{
		"cursor": nextCursor,
	})
	if resp.StatusCode != http.StatusOK || pageMap["page"].(map[string]any)["pageNo"].(float64) != 2 {
		t.Fatalf("page two response wrong: %v", pageMap)
	}

	// Undo S2 and confirm the dependent branch is stale, then rerun.
	resp, _ = postJSON(t, server.URL+"/runs/run-e2e/subs/S2/undo", map[string]string{
		"reason": "来源待核实",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("undo status = %d", resp.StatusCode)
	}

	getResp, err := http.Get(server.URL + "/runs/run-e2e")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	var current map[string]any
	_ = json.NewDecoder(getResp.Body).Decode(&current)
	getResp.Body.Close()
	if current["subs"].(map[string]any)["S4"].(map[string]any)["status"] != "stale" {
		t.Fatal("S4 must be stale after undoing S2")
	}

	resp, current = postJSON(t, server.URL+"/runs/run-e2e/rerun", map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rerun status = %d", resp.StatusCode)
	}
	if current["subs"].(map[string]any)["S4"].(map[string]any)["status"] != "done" {
		t.Fatal("S4 must recover after rerun")
	}

	// A no-op edit is a conflict, proving duplicate calls are rejected.
	editBody, _ := json.Marshal(map[string]any{
		"text": current["subs"].(map[string]any)["S1"].(map[string]any)["text"],
		"deps": []string{},
	})
	editResp, err := http.NewRequest(http.MethodPut, server.URL+"/runs/run-e2e/subs/S1", bytes.NewReader(editBody))
	if err != nil {
		t.Fatal(err)
	}
	editResp.Header.Set("Content-Type", "application/json")
	out, err := http.DefaultClient.Do(editResp)
	if err != nil {
		t.Fatalf("put: %v", err)
	}
	if out.StatusCode != http.StatusConflict {
		t.Fatalf("noop edit status = %d, want 409", out.StatusCode)
	}
	out.Body.Close()
}

func TestGapScenarioOverHTTP(t *testing.T) {
	server := setupServer(t, "正面证据")
	postJSON(t, server.URL+"/runs", map[string]string{"id": "g1", "question": "内涝?"})
	_, runMap := postJSON(t, server.URL+"/runs/g1/execute", map[string]any{})

	s2 := runMap["subs"].(map[string]any)["S2"].(map[string]any)
	if s2["status"] != "blocked" || s2["gapReason"] == "" {
		t.Fatalf("S2 should report an explicit gap: %v", s2)
	}
	s4 := runMap["subs"].(map[string]any)["S4"].(map[string]any)
	if s4["status"] != "blocked" {
		t.Fatalf("S4 should stop at the gap, got %v", s4["status"])
	}
}
