package manifest

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ValidationError aggregates every issue found in a manifest so callers can
// report all of them instead of failing on the first.
type ValidationError struct {
	Issues []Issue `json:"issues"`
}

func (e *ValidationError) Error() string {
	parts := make([]string, 0, len(e.Issues))
	for _, issue := range e.Issues {
		parts = append(parts, issue.Error())
	}
	return "manifest validation failed: " + strings.Join(parts, "; ")
}

// Validate performs structural and dependency checks against the registry.
// baseDir is used to resolve relative template/schema paths for hashing.
func (m *Manifest) Validate(reg *Registry, baseDir string) error {
	var issues []Issue
	add := func(field, msg string) { issues = append(issues, Issue{Field: field, Message: msg}) }

	if m.APIVersion != APIVersion {
		add("apiVersion", fmt.Sprintf("must be %q, got %q", APIVersion, m.APIVersion))
	}
	if m.Kind != Kind {
		add("kind", fmt.Sprintf("must be %q, got %q", Kind, m.Kind))
	}
	if m.Metadata.Name == "" {
		add("metadata.name", "is required")
	}
	if m.Metadata.Version == "" {
		add("metadata.version", "is required")
	}
	if len(m.Metadata.Owners) == 0 {
		add("metadata.owners", "at least one owner is required")
	} else {
		for i, owner := range m.Metadata.Owners {
			if strings.TrimSpace(owner) == "" {
				add(fmt.Sprintf("metadata.owners[%d]", i), "owner must not be blank")
			}
		}
	}

	m.validatePrompt(reg, baseDir, &issues)
	m.validateModel(reg, &issues)
	m.validateTools(reg, &issues)
	m.validateSchemas(reg, baseDir, &issues)
	m.validateThresholds(reg, &issues)

	if len(issues) > 0 {
		return &ValidationError{Issues: issues}
	}
	return nil
}

func (m *Manifest) validatePrompt(reg *Registry, baseDir string, issues *[]Issue) {
	p := m.Spec.Prompt
	field := "spec.prompt"
	if p.Name == "" || p.Version == "" {
		*issues = append(*issues, Issue{Field: field, Message: "name and version are required"})
		return
	}
	entry, ok := findEntry(reg.Prompts, p.Name, p.Version)
	if !ok {
		*issues = append(*issues, Issue{Field: field, Message: fmt.Sprintf("prompt %s@%s not found in registry", p.Name, p.Version)})
		return
	}
	if p.TemplateHash == "" {
		*issues = append(*issues, Issue{Field: field + ".templateHash", Message: "is required"})
	} else if p.TemplateHash != entry.Hash {
		*issues = append(*issues, Issue{Field: field + ".templateHash", Message: fmt.Sprintf("hash %q does not match registry hash %q", p.TemplateHash, entry.Hash)})
	}
	if p.TemplatePath == "" {
		*issues = append(*issues, Issue{Field: field + ".templatePath", Message: "is required"})
	} else if err := checkFileHash(baseDir, p.TemplatePath, p.TemplateHash); err != nil {
		*issues = append(*issues, Issue{Field: field + ".templatePath", Message: err.Error()})
	}
}

func (m *Manifest) validateModel(reg *Registry, issues *[]Issue) {
	mdl := m.Spec.Model
	field := "spec.model"
	if mdl.Provider == "" || mdl.Name == "" || mdl.Version == "" {
		*issues = append(*issues, Issue{Field: field, Message: "provider, name and version are required"})
		return
	}
	for _, entry := range reg.Models {
		if entry.Provider == mdl.Provider && entry.Name == mdl.Name && entry.Version == mdl.Version {
			for key, value := range mdl.Parameters {
				if max, ok := entry.MaxParameters[key]; ok && value > max {
					*issues = append(*issues, Issue{
						Field:   fmt.Sprintf("%s.parameters.%s", field, key),
						Message: fmt.Sprintf("value %g exceeds model maximum %g", value, max),
					})
				}
			}
			return
		}
	}
	*issues = append(*issues, Issue{Field: field, Message: fmt.Sprintf("model %s/%s@%s not found in registry", mdl.Provider, mdl.Name, mdl.Version)})
}

func (m *Manifest) validateTools(reg *Registry, issues *[]Issue) {
	seen := map[string]bool{}
	for i, tool := range m.Spec.Tools {
		field := fmt.Sprintf("spec.tools[%d]", i)
		if tool.Name == "" || tool.Version == "" {
			*issues = append(*issues, Issue{Field: field, Message: "name and version are required"})
			continue
		}
		key := tool.Name + "@" + tool.Version
		if seen[key] {
			*issues = append(*issues, Issue{Field: field, Message: "duplicate tool " + key})
		}
		seen[key] = true
		entry, ok := findEntry(reg.Tools, tool.Name, tool.Version)
		if !ok {
			*issues = append(*issues, Issue{Field: field, Message: "tool " + key + " not found in registry"})
			continue
		}
		if tool.Hash == "" {
			*issues = append(*issues, Issue{Field: field + ".hash", Message: "is required"})
		} else if tool.Hash != entry.Hash {
			*issues = append(*issues, Issue{Field: field + ".hash", Message: fmt.Sprintf("hash %q does not match registry hash %q", tool.Hash, entry.Hash)})
		}
		for _, scope := range tool.Scopes {
			if !contains(entry.Scopes, scope) {
				*issues = append(*issues, Issue{Field: field + ".scopes", Message: fmt.Sprintf("scope %q not permitted for %s (allowed: %s)", scope, key, strings.Join(entry.Scopes, ","))})
			}
		}
	}
}

func (m *Manifest) validateSchemas(reg *Registry, baseDir string, issues *[]Issue) {
	seen := map[string]bool{}
	for i, schema := range m.Spec.Schemas {
		field := fmt.Sprintf("spec.schemas[%d]", i)
		if schema.Name == "" || schema.Version == "" {
			*issues = append(*issues, Issue{Field: field, Message: "name and version are required"})
			continue
		}
		key := schema.Name + "@" + schema.Version
		if seen[key] {
			*issues = append(*issues, Issue{Field: field, Message: "duplicate schema " + key})
		}
		seen[key] = true
		entry, ok := findEntry(reg.Schemas, schema.Name, schema.Version)
		if !ok {
			*issues = append(*issues, Issue{Field: field, Message: "schema " + key + " not found in registry"})
			continue
		}
		if schema.Hash != entry.Hash {
			*issues = append(*issues, Issue{Field: field + ".hash", Message: fmt.Sprintf("hash %q does not match registry hash %q", schema.Hash, entry.Hash)})
		}
		if schema.SchemaPath == "" {
			*issues = append(*issues, Issue{Field: field + ".schemaPath", Message: "is required"})
		} else if err := checkFileHash(baseDir, schema.SchemaPath, schema.Hash); err != nil {
			*issues = append(*issues, Issue{Field: field + ".schemaPath", Message: err.Error()})
		}
	}
}

func (m *Manifest) validateThresholds(reg *Registry, issues *[]Issue) {
	if len(m.Spec.EvalThresholds) == 0 {
		*issues = append(*issues, Issue{Field: "spec.evalThresholds", Message: "at least one threshold is required"})
		return
	}
	seen := map[string]bool{}
	for i, threshold := range m.Spec.EvalThresholds {
		field := fmt.Sprintf("spec.evalThresholds[%d]", i)
		if threshold.Metric == "" {
			*issues = append(*issues, Issue{Field: field, Message: "metric is required"})
			continue
		}
		if seen[threshold.Metric] {
			*issues = append(*issues, Issue{Field: field, Message: "duplicate metric " + threshold.Metric})
		}
		seen[threshold.Metric] = true
		if (threshold.Min == nil) == (threshold.Max == nil) {
			*issues = append(*issues, Issue{Field: field, Message: "exactly one of min or max must be set"})
			continue
		}
		if threshold.Min != nil && threshold.Max == nil && *threshold.Min < 0 {
			*issues = append(*issues, Issue{Field: field, Message: "min must not be negative"})
		}
		boundary, ok := findBoundary(reg.Threshold, threshold.Metric)
		if !ok {
			*issues = append(*issues, Issue{Field: field, Message: "metric " + threshold.Metric + " not defined in registry"})
			continue
		}
		if threshold.Min != nil {
			if boundary.Min != nil && *threshold.Min < *boundary.Min {
				*issues = append(*issues, Issue{Field: field + ".min", Message: fmt.Sprintf("%g is below registry floor %g", *threshold.Min, *boundary.Min)})
			}
			if boundary.Max != nil && *threshold.Min > *boundary.Max {
				*issues = append(*issues, Issue{Field: field + ".min", Message: fmt.Sprintf("%g is above registry ceiling %g", *threshold.Min, *boundary.Max)})
			}
		}
		if threshold.Max != nil {
			if boundary.Max != nil && *threshold.Max > *boundary.Max {
				*issues = append(*issues, Issue{Field: field + ".max", Message: fmt.Sprintf("%g is above registry ceiling %g", *threshold.Max, *boundary.Max)})
			}
			if boundary.Min != nil && *threshold.Max < *boundary.Min {
				*issues = append(*issues, Issue{Field: field + ".max", Message: fmt.Sprintf("%g is below registry floor %g", *threshold.Max, *boundary.Min)})
			}
		}
	}
}

func findEntry(entries []RegistryEntry, name, version string) (RegistryEntry, bool) {
	for _, entry := range entries {
		if entry.Name == name && entry.Version == version {
			return entry, true
		}
	}
	return RegistryEntry{}, false
}

func findBoundary(boundaries []MetricBoundary, metric string) (MetricBoundary, bool) {
	for _, boundary := range boundaries {
		if boundary.Metric == metric {
			return boundary, true
		}
	}
	return MetricBoundary{}, false
}

func contains(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func checkFileHash(baseDir, relPath, wantHash string) error {
	path := relPath
	if !filepath.IsAbs(path) {
		path = filepath.Join(baseDir, relPath)
	}
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("cannot open %s: %w", relPath, err)
	}
	defer file.Close()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return fmt.Errorf("cannot hash %s: %w", relPath, err)
	}
	gotHash := hex.EncodeToString(hasher.Sum(nil))
	if gotHash != wantHash {
		return fmt.Errorf("file %s hash mismatch: manifest wants %s, file is %s", relPath, wantHash, gotHash)
	}
	return nil
}
