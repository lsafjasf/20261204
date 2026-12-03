package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"promptdeploy/internal/manifest"
	"promptdeploy/internal/store"
)

func TestServerRendersManifestAndHealth(t *testing.T) {
	baseDir := t.TempDir()
	manifestDir := filepath.Join(baseDir, "manifests")
	if err := os.MkdirAll(manifestDir, 0o755); err != nil {
		t.Fatal(err)
	}
	templatePath := filepath.Join(baseDir, "prompt.tmpl")
	if err := os.WriteFile(templatePath, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	hash := manifestHash(t, templatePath)

	m := &manifest.Manifest{
		APIVersion: manifest.APIVersion,
		Kind:       manifest.Kind,
		Metadata:   manifest.Metadata{Name: "p", Version: "1", Owners: []string{"o@x"}},
		Spec: manifest.Spec{
			Prompt:         manifest.PromptRef{Name: "p", Version: "1", TemplatePath: "prompt.tmpl", TemplateHash: hash},
			Model:          manifest.ModelRef{Provider: "x", Name: "m", Version: "1"},
			EvalThresholds: []manifest.Threshold{{Metric: "accuracy", Min: floatPtr(0.9)}},
		},
	}
	if err := manifest.SaveManifest(filepath.Join(manifestDir, "p.json"), m); err != nil {
		t.Fatal(err)
	}
	registry := &manifest.Registry{
		Prompts:   []manifest.RegistryEntry{{Name: "p", Version: "1", Hash: hash}},
		Models:    []manifest.ModelEntry{{Provider: "x", Name: "m", Version: "1"}},
		Threshold: []manifest.MetricBoundary{{Metric: "accuracy", Min: floatPtr(0.8), Max: floatPtr(1)}},
	}
	historyStore, err := store.Open(filepath.Join(baseDir, "store"))
	if err != nil {
		t.Fatal(err)
	}
	server := NewServer(manifestDir, baseDir, historyStore, registry)

	index := httptest.NewRecorder()
	server.ServeHTTP(index, httptest.NewRequest(http.MethodGet, "/", nil))
	if index.Code != http.StatusOK || !strings.Contains(index.Body.String(), "提示词部署清单") {
		t.Fatalf("index page failed: code=%d body=%s", index.Code, index.Body.String())
	}

	detail := httptest.NewRecorder()
	server.ServeHTTP(detail, httptest.NewRequest(http.MethodGet, "/manifests/p.json", nil))
	if detail.Code != http.StatusOK || !strings.Contains(detail.Body.String(), "可发布") {
		t.Fatalf("manifest detail failed: code=%d", detail.Code)
	}

	health := httptest.NewRecorder()
	server.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if health.Code != http.StatusOK || !strings.Contains(health.Body.String(), "ok") {
		t.Fatalf("health failed: code=%d", health.Code)
	}
}

func manifestHash(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return sha256Hex(data)
}

func floatPtr(v float64) *float64 { return &v }
