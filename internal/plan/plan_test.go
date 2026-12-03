package plan

import (
	"path/filepath"
	"testing"

	"tool-discovery/internal/registry"
)

func testRegistry() *registry.Registry {
	return &registry.Registry{
		SchemaVersion: "registry/v1",
		Tools: []registry.Tool{{
			ID:             "tool-a",
			Version:        "1.0.0",
			Capabilities:   []string{"weather.forecast"},
			RequiredScopes: []string{"geo:read"},
			Cost:           registry.Cost{Currency: "CNY", PerCall: 1},
			Latency:        registry.Latency{P50Millis: 10, P95Millis: 20},
			OutputContract: registry.OutputContract{
				Schema: "schema-a", Format: "application/json", Version: "1.0",
			},
		}},
	}
}

func TestSaveAndReadRoundTrip(t *testing.T) {
	reg := testRegistry()
	pending := Build("plan-1", "task-1", "weather",
		[]SelectedTool{NewSelection(reg.Tools[0], "weather.forecast")})

	dir := t.TempDir()
	path, err := Save(dir, pending)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if filepath.Base(path) != "plan-1.json" {
		t.Fatalf("unexpected path: %s", path)
	}
	loaded, err := Read(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if loaded.Status != StatusPendingConfirmation || loaded.Executed {
		t.Fatalf("plan must stay pending and unexecuted: %+v", loaded)
	}

	readback := Verify(loaded, reg)
	if !readback.Valid {
		t.Fatalf("fresh plan must be valid: %v", readback.Reasons)
	}
}

func TestVerifyDetectsVersionChange(t *testing.T) {
	reg := testRegistry()
	pending := Build("plan-2", "task-1", "weather",
		[]SelectedTool{NewSelection(reg.Tools[0], "weather.forecast")})

	reg.Tools[0].Version = "2.0.0"
	readback := Verify(&pending, reg)
	if readback.Valid {
		t.Fatal("plan must be invalid after version change")
	}
	if len(readback.Reasons) == 0 {
		t.Fatal("expected invalidation reasons")
	}
}

func TestVerifyDetectsScopeChange(t *testing.T) {
	reg := testRegistry()
	pending := Build("plan-3", "task-1", "weather",
		[]SelectedTool{NewSelection(reg.Tools[0], "weather.forecast")})

	reg.Tools[0].RequiredScopes = []string{"geo:read", "weather.history:read"}
	readback := Verify(&pending, reg)
	if readback.Valid {
		t.Fatal("plan must be invalid after permission change")
	}
}

func TestVerifyDetectsRemovedTool(t *testing.T) {
	reg := testRegistry()
	pending := Build("plan-4", "task-1", "weather",
		[]SelectedTool{NewSelection(reg.Tools[0], "weather.forecast")})

	reg.Tools = nil
	readback := Verify(&pending, reg)
	if readback.Valid {
		t.Fatal("plan must be invalid when tool is removed")
	}
}

func TestVerifyDetectsExecutedPlan(t *testing.T) {
	reg := testRegistry()
	pending := Build("plan-5", "task-1", "weather",
		[]SelectedTool{NewSelection(reg.Tools[0], "weather.forecast")})
	pending.Executed = true

	readback := Verify(&pending, reg)
	if readback.Valid {
		t.Fatal("executed plan must not remain a valid recommendation")
	}
}
