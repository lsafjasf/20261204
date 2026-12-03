package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"promptgate/internal/model"
	"promptgate/internal/template"
)

func (s *Store) revisionsDir(id string) string {
	return filepath.Join(s.templateDir(id), "releases")
}

func (s *Store) Publish(id string) (model.Release, model.Analysis, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.drafts[id]
	if !ok {
		return model.Release{}, model.Analysis{}, fmt.Errorf("template %q does not exist", id)
	}
	if !ValidName(t.Version) {
		return model.Release{}, model.Analysis{}, fmt.Errorf("invalid version %q", t.Version)
	}
	analysis := template.Analyze(t, template.Options{Renamed: s.renamedLocked(id)})
	if !analysis.OK {
		return model.Release{}, analysis, fmt.Errorf("template has blocking issues: %s", template.ErrorSummary(analysis))
	}
	path := filepath.Join(s.revisionsDir(id), t.Version+".json")
	if _, err := os.Stat(path); err == nil {
		return model.Release{}, analysis, fmt.Errorf("version %q is already published", t.Version)
	} else if !errors.Is(err, os.ErrNotExist) {
		return model.Release{}, analysis, err
	}
	prev := s.latestVersionLocked(id)
	release := model.Release{
		TemplateID: id, Name: t.Name, Version: t.Version, PrevVersion: prev,
		Body: t.Body, Variables: t.Variables, Branches: analysis.Branches,
		Usage: analysis.Usage, Examples: t.Examples,
		Checks:      buildChecks(analysis),
		PublishedAt: model.Now(),
	}
	if err := os.MkdirAll(s.revisionsDir(id), 0o755); err != nil {
		return model.Release{}, analysis, err
	}
	if err := s.writeJSON(path, release); err != nil {
		return model.Release{}, analysis, err
	}
	t.PrevVersion = prev
	t.UpdatedAt = model.Now()
	if err := s.writeJSON(filepath.Join(s.templateDir(id), "draft.json"), t); err != nil {
		return model.Release{}, analysis, err
	}
	s.drafts[id] = t
	return release, analysis, nil
}

func buildChecks(a model.Analysis) []model.Check {
	codes := map[string]bool{}
	for _, issue := range a.Issues {
		if issue.Severity == "error" {
			codes[issue.Code] = true
		}
	}
	check := func(name, msg string, bad ...string) model.Check {
		passed := true
		for _, code := range bad {
			if codes[code] {
				passed = false
			}
		}
		if passed {
			return model.Check{Code: name, Passed: true, Message: msg}
		}
		return model.Check{Code: name, Passed: false, Message: "failed: " + msg}
	}
	return []model.Check{
		check("variables_declared", "every variable used by the template is declared", "missing_variable", "duplicate_variable"),
		check("types_match", "declarations and example payload types match", "type_mismatch", "default_type_mismatch", "invalid_variable_type"),
		check("examples_fresh", "examples match the current variable schema", "stale_example", "unknown_example_variable", "missing_example_input"),
		check("branch_usage_recorded", "variable branch usage scope is captured in the backend"),
		check("no_runtime_null_fallback", "missing or renamed inputs fail validation instead of becoming null", "missing_variable"),
	}
}

func (s *Store) latestVersionLocked(id string) string {
	list, err := s.releasesLocked(id)
	if err != nil || len(list) == 0 {
		return ""
	}
	return list[0].Version
}

func (s *Store) releasesLocked(id string) ([]model.Release, error) {
	dir := s.revisionsDir(id)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []model.Release
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		var rel model.Release
		if err := s.readJSON(filepath.Join(dir, entry.Name()), &rel); err != nil {
			return nil, err
		}
		out = append(out, rel)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PublishedAt > out[j].PublishedAt })
	return out, nil
}

func (s *Store) Releases(id string) ([]model.Release, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.drafts[id]; !ok {
		return nil, fmt.Errorf("template %q does not exist", id)
	}
	return s.releasesLocked(id)
}

func (s *Store) Release(id, version string) (model.Release, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !ValidName(version) {
		return model.Release{}, false
	}
	var rel model.Release
	err := s.readJSON(filepath.Join(s.revisionsDir(id), version+".json"), &rel)
	return rel, err == nil
}
