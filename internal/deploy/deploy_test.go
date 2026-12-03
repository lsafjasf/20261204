package deploy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"promptdeploy/internal/manifest"
)

type fixture struct {
	baseDir      string
	manifestPath string
	tapePath     string
	registryPath string
	storeRoot    string
	manifest     *manifest.Manifest
}

func setupFixture(t *testing.T, passing bool) fixture {
	t.Helper()
	baseDir := t.TempDir()
	storeRoot := filepath.Join(t.TempDir(), "store")

	templatePath := filepath.Join(baseDir, "prompt.tmpl")
	schemaPath := filepath.Join(baseDir, "schema.json")
	mustWrite(t, templatePath, []byte("hello {{.name}}"))
	mustWrite(t, schemaPath, []byte(`{"type":"object"}`))

	templateHash := fileHash(templatePath)
	schemaHash := fileHash(schemaPath)
	minAccuracy := 0.9
	m := &manifest.Manifest{
		APIVersion: manifest.APIVersion,
		Kind:       manifest.Kind,
		Metadata: manifest.Metadata{
			Name: "p", Version: "1.0.0", Owners: []string{"owner@example.com"},
		},
		Spec: manifest.Spec{
			Prompt: manifest.PromptRef{Name: "p", Version: "1.0.0",
				TemplatePath: "prompt.tmpl", TemplateHash: templateHash},
			Model: manifest.ModelRef{Provider: "x", Name: "m", Version: "1"},
			Schemas: []manifest.SchemaRef{{Name: "s", Version: "1",
				SchemaPath: "schema.json", Hash: schemaHash}},
			EvalThresholds: []manifest.Threshold{{Metric: "accuracy", Min: &minAccuracy}},
		},
	}
	registry := &manifest.Registry{
		Prompts:   []manifest.RegistryEntry{{Name: "p", Version: "1.0.0", Hash: templateHash}},
		Models:    []manifest.ModelEntry{{Provider: "x", Name: "m", Version: "1"}},
		Schemas:   []manifest.RegistryEntry{{Name: "s", Version: "1", Hash: schemaHash}},
		Threshold: []manifest.MetricBoundary{{Metric: "accuracy", Min: floatPtr(0.8), Max: floatPtr(1)}},
	}
	accuracy := 0.95
	if !passing {
		accuracy = 0.5
	}
	tape := map[string]any{
		"name":    "tape",
		"metrics": map[string]float64{"accuracy": accuracy},
	}

	registryPath := filepath.Join(baseDir, "registry.json")
	writeJSON(t, registryPath, registry)
	manifestPath := filepath.Join(baseDir, "manifest.json")
	writeJSON(t, manifestPath, m)
	tapePath := filepath.Join(baseDir, "tape.json")
	writeJSON(t, tapePath, tape)

	return fixture{
		baseDir: baseDir, manifestPath: manifestPath, tapePath: tapePath,
		registryPath: registryPath, storeRoot: storeRoot, manifest: m,
	}
}

func TestPublishAllowedAndReceiptPersisted(t *testing.T) {
	f := setupFixture(t, true)
	service, err := NewService(f.registryPath, f.baseDir, f.storeRoot, f.tapePath)
	if err != nil {
		t.Fatal(err)
	}
	result, err := service.Publish(f.manifest, f.manifestPath, f.tapePath, "tester")
	if err != nil {
		t.Fatal(err)
	}
	if !result.Allowed || result.Receipt.Status != "success" {
		t.Fatalf("expected successful publish, got %+v", result.Receipt.BlockReasons)
	}
	if _, err := os.Stat(result.Record.ReceiptPath); err != nil {
		t.Fatalf("receipt not persisted: %v", err)
	}
	if result.Receipt.SimReport == nil || !result.Receipt.SimReport.AllPassed {
		t.Fatal("receipt must retain the mock simulation report")
	}
}

func TestPublishBlockedByFailingMock(t *testing.T) {
	f := setupFixture(t, false)
	service, err := NewService(f.registryPath, f.baseDir, f.storeRoot, f.tapePath)
	if err != nil {
		t.Fatal(err)
	}
	result, err := service.Publish(f.manifest, f.manifestPath, f.tapePath, "tester")
	if err != nil {
		t.Fatal(err)
	}
	if result.Allowed {
		t.Fatal("inconsistent/failing checklist must block publish")
	}
	if len(result.Receipt.BlockReasons) == 0 {
		t.Fatal("blocked receipt must record reasons")
	}
	history, err := service.Store.LoadHistory()
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Records) != 1 || history.Records[0].Status != "blocked" {
		t.Fatalf("expected one blocked history record, got %+v", history.Records)
	}
}

func TestRollbackRequiresPriorSuccessThenSucceeds(t *testing.T) {
	f := setupFixture(t, true)
	service, err := NewService(f.registryPath, f.baseDir, f.storeRoot, f.tapePath)
	if err != nil {
		t.Fatal(err)
	}

	first, err := service.Rollback(f.manifest, f.manifestPath, f.tapePath, "tester")
	if err != nil {
		t.Fatal(err)
	}
	if first.Allowed {
		t.Fatal("rollback without prior success must be blocked")
	}

	if _, err := service.Publish(f.manifest, f.manifestPath, f.tapePath, "tester"); err != nil {
		t.Fatal(err)
	}
	second, err := service.Rollback(f.manifest, f.manifestPath, f.tapePath, "tester")
	if err != nil {
		t.Fatal(err)
	}
	if !second.Allowed || second.Receipt.Action != "rollback" {
		t.Fatalf("rollback of a previously released same-version manifest must succeed, got %+v", second.Receipt)
	}
}

func mustWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, path, data)
}

func fileHash(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func floatPtr(v float64) *float64 { return &v }
