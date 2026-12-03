package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"capabilityrouter/internal/capability"
)

func TestStorePersistsMissingCapabilitiesAndChain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "degradations.json")
	degStore, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	record := Record{
		ID:                  "plan_test",
		RequestID:           "req_test",
		RecordedAt:          time.Now().UTC(),
		ModelID:             "weak",
		ModelName:           "Weak",
		Provider:            "local-mock",
		RegistryRevision:    3,
		MissingCapabilities: []capability.Capability{capability.ToolCalling, capability.Streaming},
		DegradationChain: []capability.DegradationStep{
			{Order: 1, Capability: capability.ToolCalling, Action: "remove_tools"},
			{Order: 2, Capability: capability.Streaming, Action: "disable_streaming"},
		},
	}
	if err := degStore.Append(record); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var document Document
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	if len(document.Records) != 1 {
		t.Fatalf("records = %d", len(document.Records))
	}
	loaded, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Records(0)) != 1 {
		t.Fatal("reloaded store lost records")
	}
}

func TestStoreInitializesEmptyJSONFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "degradations.json")
	degStore, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(degStore.Path())
	if err != nil {
		t.Fatal(err)
	}
	var document Document
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	if document.SchemaVersion != 1 || len(document.Records) != 0 {
		t.Fatalf("unexpected initial document: %+v", document)
	}
}
