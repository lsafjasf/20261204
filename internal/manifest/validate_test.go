package manifest

import (
	"strings"
	"testing"
)

func ptr(v float64) *float64 { return &v }

func validManifest() *Manifest {
	return &Manifest{
		APIVersion: APIVersion,
		Kind:       Kind,
		Metadata: Metadata{
			Name:    "support-reply",
			Version: "2.1.0",
			Owners:  []string{"ai-platform@example.com"},
		},
		Spec: Spec{
			Prompt: PromptRef{
				Name: "support-reply", Version: "2.1.0",
				TemplatePath: "testdata/sample-template.tmpl",
				TemplateHash: "sha256-placeholder",
			},
			Model: ModelRef{Provider: "acme-llm", Name: "assistant-7b", Version: "2026-11",
				Parameters: map[string]float64{"temperature": 0.3}},
			Tools: []ToolRef{{Name: "ticket-lookup", Version: "1.4.0", Hash: "tool-hash",
				Scopes: []string{"ticket:read"}}},
			Schemas: []SchemaRef{{Name: "support-reply-output", Version: "1.0.0",
				SchemaPath: "testdata/sample-schema.json", Hash: "schema-hash"}},
			EvalThresholds: []Threshold{
				{Metric: "accuracy", Min: ptr(0.9)},
				{Metric: "latencyP95Ms", Max: ptr(2000)},
			},
		},
	}
}

func writeTestAssets(t *testing.T) (string, string) {
	t.Helper()
	templatePath := "../../testdata/sample-template.tmpl"
	schemaPath := "../../testdata/sample-schema.json"
	templateHash := sha256HexFile(t, templatePath)
	schemaHash := sha256HexFile(t, schemaPath)
	return templateHash, schemaHash
}

func testRegistry(t *testing.T) *Registry {
	templateHash, schemaHash := writeTestAssets(t)
	m := validManifest()
	m.Spec.Prompt.TemplateHash = templateHash
	m.Spec.Schemas[0].Hash = schemaHash
	return &Registry{
		Prompts: []RegistryEntry{{Name: "support-reply", Version: "2.1.0", Hash: templateHash}},
		Models: []ModelEntry{{Provider: "acme-llm", Name: "assistant-7b", Version: "2026-11",
			MaxParameters: map[string]float64{"temperature": 1}}},
		Tools:   []RegistryEntry{{Name: "ticket-lookup", Version: "1.4.0", Hash: "tool-hash", Scopes: []string{"ticket:read"}}},
		Schemas: []RegistryEntry{{Name: "support-reply-output", Version: "1.0.0", Hash: schemaHash}},
		Threshold: []MetricBoundary{{Metric: "accuracy", Min: ptr(0.8), Max: ptr(1)},
			{Metric: "latencyP95Ms", Max: ptr(3000)}},
	}
}

func TestValidateAcceptsConsistentManifest(t *testing.T) {
	registry := testRegistry(t)
	templateHash, schemaHash := writeTestAssets(t)
	m := validManifest()
	m.Spec.Prompt.TemplateHash = templateHash
	m.Spec.Schemas[0].Hash = schemaHash
	if err := m.Validate(registry, "../.."); err != nil {
		t.Fatalf("expected valid manifest, got %v", err)
	}
}

func TestValidateAggregatesMultipleIssues(t *testing.T) {
	registry := testRegistry(t)
	m := validManifest()
	m.APIVersion = "wrong"
	m.Metadata.Owners = nil
	m.Spec.Model.Version = "missing-version"
	m.Spec.Tools[0].Scopes = []string{"forbidden"}
	m.Spec.EvalThresholds = []Threshold{{Metric: "accuracy", Min: ptr(0.5), Max: ptr(0.9)}}

	err := m.Validate(registry, "../..")
	if err == nil {
		t.Fatal("expected validation error")
	}
	validationErr, ok := err.(*ValidationError)
	if !ok {
		t.Fatalf("expected ValidationError, got %T", err)
	}
	if len(validationErr.Issues) < 4 {
		t.Fatalf("expected at least 4 aggregated issues, got %d: %v", len(validationErr.Issues), validationErr.Issues)
	}
	joined := err.Error()
	for _, want := range []string{"apiVersion", "owners", "model", "scopes", "exactly one"} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected issue mentioning %q in %q", want, joined)
		}
	}
}

func TestValidateRejectsThresholdOutsideRegistry(t *testing.T) {
	registry := testRegistry(t)
	templateHash, schemaHash := writeTestAssets(t)
	m := validManifest()
	m.Spec.Prompt.TemplateHash = templateHash
	m.Spec.Schemas[0].Hash = schemaHash
	m.Spec.EvalThresholds = []Threshold{{Metric: "accuracy", Min: ptr(0.7)}}

	err := m.Validate(registry, "../..")
	if err == nil || !strings.Contains(err.Error(), "below registry floor") {
		t.Fatalf("expected registry floor error, got %v", err)
	}
}

func TestComputeIDIsStableForSameContent(t *testing.T) {
	m1 := validManifest()
	m2 := validManifest()
	id1, err := m1.ComputeID()
	if err != nil {
		t.Fatal(err)
	}
	id2, err := m2.ComputeID()
	if err != nil {
		t.Fatal(err)
	}
	if id1 != id2 || !strings.HasPrefix(id1, "man-") {
		t.Fatalf("expected stable prefixed IDs, got %q and %q", id1, id2)
	}
	m2.Metadata.Annotations = map[string]string{"note": "changed"}
	id3, _ := m2.ComputeID()
	if id3 == id1 {
		t.Fatal("manifest ID must change when checklist content changes")
	}
}
