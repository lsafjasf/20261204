package mockreplay

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"tool-discovery/internal/registry"
)

func writeRegistryAndMock(t *testing.T) (*registry.Registry, string) {
	t.Helper()
	dir := t.TempDir()
	mockDir := filepath.Join(dir, "data", "mocks")
	if err := os.MkdirAll(mockDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	payload := `{"source":"mock-recording","ok":true}`
	if err := os.WriteFile(filepath.Join(mockDir, "a.json"), []byte(payload), 0o644); err != nil {
		t.Fatalf("write mock: %v", err)
	}
	reg := &registry.Registry{
		SchemaVersion: "registry/v1",
		Tools: []registry.Tool{{
			ID:           "tool-a",
			Version:      "1.0.0",
			Capabilities: []string{"weather.forecast"},
			OutputContract: registry.OutputContract{
				Schema:     "schema-a",
				Format:     "application/json",
				Version:    "1.0",
				SamplePath: filepath.Join("data", "mocks", "a.json"),
			},
			Cost:    registry.Cost{Currency: "CNY", PerCall: 1},
			Latency: registry.Latency{P50Millis: 10, P95Millis: 20},
		}},
	}
	return reg, dir
}

func TestReplayReturnsLocalRecording(t *testing.T) {
	reg, dir := writeRegistryAndMock(t)
	replayer := New(dir)

	recording, err := replayer.Replay(reg.Tools[0], "weather.forecast")
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if !recording.Replayed {
		t.Fatal("recording must be marked replayed")
	}
	if !json.Valid(recording.Payload) {
		t.Fatal("replayed payload must be valid JSON")
	}
	if recording.Contract != "schema-a#1.0" {
		t.Fatalf("unexpected contract reference: %s", recording.Contract)
	}
}

func TestReplayRejectsUnsupportedCapability(t *testing.T) {
	reg, dir := writeRegistryAndMock(t)
	replayer := New(dir)
	if _, err := replayer.Replay(reg.Tools[0], "image.generate"); err == nil {
		t.Fatal("expected error for unsupported capability")
	}
}

func TestReplayFailsWhenRecordingMissing(t *testing.T) {
	reg, _ := writeRegistryAndMock(t)
	replayer := New(t.TempDir())
	if _, err := replayer.Replay(reg.Tools[0], "weather.forecast"); err == nil {
		t.Fatal("expected error when mock file is absent")
	}
}
