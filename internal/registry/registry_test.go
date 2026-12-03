package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleRegistry = `{
  "schemaVersion": "registry/v1",
  "updatedAt": "2026-12-04T02:00:00+08:00",
  "tools": [
    {
      "id": "tool-a",
      "name": "Tool A",
      "vendor": "acme",
      "version": "1.0.0",
      "capabilities": ["weather.forecast"],
      "keywords": ["weather"],
      "requiredScopes": ["geo:read"],
      "cost": { "currency": "CNY", "perCall": 2, "tier": "standard" },
      "latency": { "p50Millis": 100, "p95Millis": 300, "timeoutMs": 2000 },
      "outputContract": {
        "schema": "https://example.local/schema-a.json",
        "format": "application/json",
        "version": "1.0",
        "samplePath": "data/mocks/a.json"
      },
      "deprecated": false
    }
  ]
}`

func TestDecodeValidRegistry(t *testing.T) {
	reg, err := Decode(strings.NewReader(sampleRegistry))
	if err != nil {
		t.Fatalf("decode registry: %v", err)
	}
	if len(reg.Tools) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(reg.Tools))
	}
	tool, ok := reg.Find("tool-a")
	if !ok {
		t.Fatal("tool-a not found")
	}
	if tool.Fingerprint() == "" {
		t.Fatal("fingerprint must not be empty")
	}
}

func TestDecodeRejectsUnknownField(t *testing.T) {
	bad := strings.Replace(sampleRegistry, `"deprecated": false`, `"deprecated": false, "surprise": true`, 1)
	if _, err := Decode(strings.NewReader(bad)); err == nil {
		t.Fatal("expected error for unknown field")
	}
}

func TestDecodeRejectsInvalidTool(t *testing.T) {
	bad := strings.Replace(sampleRegistry, `"p50Millis": 100`, `"p50Millis": 0`, 1)
	if _, err := Decode(strings.NewReader(bad)); err == nil {
		t.Fatal("expected validation error for invalid latency")
	}
}

func TestFingerprintChangesOnVersionAndScopes(t *testing.T) {
	reg, err := Decode(strings.NewReader(sampleRegistry))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	original := reg.Tools[0]
	base := original.Fingerprint()

	bumped := original
	bumped.Version = "1.0.1"
	if bumped.Fingerprint() == base {
		t.Fatal("fingerprint must change when version changes")
	}

	rescoped := original
	rescoped.RequiredScopes = append(rescoped.RequiredScopes, "mail:send")
	if rescoped.Fingerprint() == base {
		t.Fatal("fingerprint must change when scopes change")
	}
}

func TestLoadFromFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "registry.json")
	if err := os.WriteFile(path, []byte(sampleRegistry), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := Load(path); err != nil {
		t.Fatalf("load: %v", err)
	}
}
