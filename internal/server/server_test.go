package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"capabilityrouter/internal/capability"
	"capabilityrouter/internal/mockvendor"
	"capabilityrouter/internal/store"
)

const pixelPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="

func newTestApp(t *testing.T) (*App, *mockvendor.Mock, *store.Store) {
	t.Helper()
	registry := capability.NewRegistry()
	degStore, err := store.New(filepath.Join(t.TempDir(), "degradations.json"))
	if err != nil {
		t.Fatal(err)
	}
	mock := mockvendor.New()
	app := New(mock, registry, degStore)
	if _, err := app.Probe(context.Background()); err != nil {
		t.Fatal(err)
	}
	return app, mock, degStore
}

func TestModelsEndpointMarksCapabilityPanel(t *testing.T) {
	app, _, _ := newTestApp(t)
	recorder := httptest.NewRecorder()
	app.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/models", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", recorder.Code, recorder.Body.String())
	}
	var response modelsResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.RegistryRevision == 0 || len(response.Models) != 4 {
		t.Fatalf("unexpected response: %+v", response)
	}
	pocket := findRow(response.Panel.Rows, "pocket-1b")
	if pocket == nil {
		t.Fatal("pocket row missing")
	}
	if pocket.Cells[0].Mark != "✗" || pocket.Cells[1].Mark != "✗" {
		t.Fatalf("pocket marks = %+v", pocket.Cells)
	}
}

func TestRunDegradesAndPersistsDecision(t *testing.T) {
	app, _, degStore := newTestApp(t)
	request := map[string]any{
		"prompt":         "calculate and inspect the image",
		"model_id":       "pocket-1b",
		"context_length": 40000,
		"required_capabilities": []string{
			"tool_calling", "streaming", "structured_json", "multimodal", "context_length",
		},
		"tools": []map[string]any{{
			"type":     "function",
			"function": map[string]any{"name": "calculator"},
		}},
		"stream":          true,
		"response_format": map[string]any{"type": "json_object"},
		"images": []map[string]any{{
			"name": "pixel.png", "media_type": "image/png", "data_base64": pixelPNG,
		}},
	}
	recorder := httptest.NewRecorder()
	app.Handler().ServeHTTP(recorder, jsonRequest(t, http.MethodPost, "/api/run", request))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", recorder.Code, recorder.Body.String())
	}
	var response runResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Plan.MissingCapabilities) != 4 {
		t.Fatalf("missing = %v", response.Plan.MissingCapabilities)
	}
	if len(response.Plan.DegradationChain) != 4 {
		t.Fatalf("chain = %+v", response.Plan.DegradationChain)
	}
	if response.Plan.Payload.Tools != nil || response.Plan.Payload.Stream || response.Plan.Payload.Images != nil {
		t.Fatalf("unsafe payload reached execution: %+v", response.Plan.Payload)
	}
	if !response.Persisted {
		t.Fatal("degradation decision was not persisted")
	}
	records := degStore.Records(0)
	if len(records) != 1 || len(records[0].MissingCapabilities) != 4 {
		t.Fatalf("persisted records = %+v", records)
	}
}

func TestCapabilityChangeRevalidatesNegotiationToken(t *testing.T) {
	app, _, _ := newTestApp(t)
	request := map[string]any{
		"prompt":                "inspect the image",
		"model_id":              "aurora-7b",
		"required_capabilities": []string{"multimodal", "structured_json"},
		"response_format":       map[string]any{"type": "json_object"},
		"images": []map[string]any{{
			"name": "pixel.png", "media_type": "image/png", "data_base64": pixelPNG,
		}},
	}
	recorder := httptest.NewRecorder()
	app.Handler().ServeHTTP(recorder, jsonRequest(t, http.MethodPost, "/api/negotiate", request))
	if recorder.Code != http.StatusOK {
		t.Fatalf("negotiate status = %d, body=%s", recorder.Code, recorder.Body.String())
	}
	var negotiation negotiateResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &negotiation); err != nil {
		t.Fatal(err)
	}
	if negotiation.Plan.Degraded() {
		t.Fatalf("initial plan unexpectedly degraded: %+v", negotiation.Plan)
	}

	recorder = httptest.NewRecorder()
	app.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/mock/drift", bytes.NewBufferString("{}")))
	if recorder.Code != http.StatusOK {
		t.Fatalf("drift status = %d, body=%s", recorder.Code, recorder.Body.String())
	}

	recorder = httptest.NewRecorder()
	runBody := map[string]any{"negotiation_id": negotiation.Plan.ID}
	app.Handler().ServeHTTP(recorder, jsonRequest(t, http.MethodPost, "/api/run", runBody))
	if recorder.Code != http.StatusOK {
		t.Fatalf("run status = %d, body=%s", recorder.Code, recorder.Body.String())
	}
	var response runResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if !response.Revalidated {
		t.Fatal("stale negotiation was not revalidated")
	}
	if response.Plan.RegistryRevision != 2 {
		t.Fatalf("revision = %d, want 2", response.Plan.RegistryRevision)
	}
	if !containsCapability(response.Plan.MissingCapabilities, capability.Multimodal) {
		t.Fatalf("drift did not remove multimodal: %v", response.Plan.MissingCapabilities)
	}
}

func TestStreamingUsesSSEEvents(t *testing.T) {
	app, _, _ := newTestApp(t)
	request := map[string]any{
		"prompt":                "stream a local response",
		"stream":                true,
		"required_capabilities": []string{"streaming"},
	}
	recorder := httptest.NewRecorder()
	app.Handler().ServeHTTP(recorder, jsonRequest(t, http.MethodPost, "/api/run", request))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", recorder.Code, recorder.Body.String())
	}
	if contentType := recorder.Header().Get("Content-Type"); !strings.Contains(contentType, "text/event-stream") {
		t.Fatalf("content type = %q", contentType)
	}
	body := recorder.Body.String()
	for _, marker := range []string{`"type":"meta"`, `"type":"delta"`, `"type":"done"`} {
		if !strings.Contains(body, marker) {
			t.Fatalf("SSE body missing %s: %s", marker, body)
		}
	}
}

func jsonRequest(t *testing.T, method, target string, body any) *http.Request {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(method, target, bytes.NewReader(raw))
	request.Header.Set("Content-Type", "application/json")
	return request
}

func findRow(rows []panelRow, id string) *panelRow {
	for index := range rows {
		if rows[index].ModelID == id {
			return &rows[index]
		}
	}
	return nil
}

func containsCapability(items []capability.Capability, wanted capability.Capability) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}
