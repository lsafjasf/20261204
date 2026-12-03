package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"wfupgrade/internal/engine"
	"wfupgrade/internal/mock"
	"wfupgrade/internal/store"
)

func TestUpgradeLifecycleOverHTTP(t *testing.T) {
	dataStore, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := dataStore.SaveDefinition(mock.SeedV1(time.Now().UTC())); err != nil {
		t.Fatal(err)
	}

	workflowEngine := engine.New(dataStore, 20*time.Millisecond)
	defer workflowEngine.Shutdown()

	application := NewApplication(dataStore, workflowEngine)
	server := httptest.NewServer(application.Handler())
	defer server.Close()

	post := func(path string, body any) (int, map[string]any) {
		raw, _ := json.Marshal(body)
		response, err := http.Post(server.URL+path, "application/json", bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var decoded map[string]any
		_ = json.NewDecoder(response.Body).Decode(&decoded)
		return response.StatusCode, decoded
	}
	get := func(path string) (int, any) {
		response, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var decoded any
		_ = json.NewDecoder(response.Body).Decode(&decoded)
		return response.StatusCode, decoded
	}

	if status, _ := post("/api/workflows/order-fulfillment/instances",
		map[string]any{"input": map[string]any{"recordCount": 5}}); status != http.StatusCreated {
		t.Fatalf("start instance status = %d", status)
	}

	time.Sleep(200 * time.Millisecond)

	status, upgrade := post("/api/workflows/order-fulfillment/mock-upgrade", map[string]any{})
	if status != http.StatusCreated {
		t.Fatalf("mock upgrade status = %d body=%v", status, upgrade)
	}
	simulation, _ := upgrade["simulation"].(map[string]any)
	simulationID, _ := simulation["id"].(string)
	if simulationID == "" {
		t.Fatalf("missing simulation id: %v", upgrade)
	}

	if status, _ := get("/api/diff/order-fulfillment/from/1/to/2"); status != http.StatusOK {
		t.Fatalf("diff status = %d", status)
	}
	if status, tasks := get("/api/manual-tasks"); status != http.StatusOK {
		t.Fatalf("manual tasks status = %d", status)
	} else if len(tasks.([]any)) == 0 {
		t.Fatal("expected manual tasks for unmappable steps")
	}

	status, applied := post("/api/simulations/"+simulationID+"/apply", map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("apply status = %d body=%v", status, applied)
	}

	if status, _ := post("/api/workflows/order-fulfillment/instances", map[string]any{}); status != http.StatusCreated {
		t.Fatalf("second instance status = %d", status)
	}
	if status, history := get("/api/history"); status != http.StatusOK || len(history.([]any)) == 0 {
		t.Fatalf("history status=%d events=%v", status, history)
	}

	if response, err := http.Get(server.URL + "/"); err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("index page status = %d err=%v", response.StatusCode, err)
	}
	if response, err := http.Get(server.URL + "/static/app.js"); err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("static asset status = %d err=%v", response.StatusCode, err)
	}
}
