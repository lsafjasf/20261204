package review

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Store keeps all review data on the local filesystem as JSON files.
type Store struct {
	Root string
}

func NewStore(root string) *Store {
	return &Store{Root: root}
}

func (s *Store) path(parts ...string) string {
	return filepath.Join(append([]string{s.Root}, parts...)...)
}

func readJSON[T any](path string) (T, error) {
	var zero T
	data, err := os.ReadFile(path)
	if err != nil {
		return zero, err
	}
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		return zero, fmt.Errorf("parse %s: %w", path, err)
	}
	return out, nil
}

func writeJSON(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Store) LoadSamples() ([]Sample, error) {
	return readJSON[[]Sample](s.path("samples.json"))
}

func (s *Store) SaveSamples(samples []Sample) error {
	return writeJSON(s.path("samples.json"), samples)
}

func (s *Store) LoadGlossary() ([]GlossaryEntry, error) {
	return readJSON[[]GlossaryEntry](s.path("glossary.json"))
}

func (s *Store) SaveGlossary(entries []GlossaryEntry) error {
	return writeJSON(s.path("glossary.json"), entries)
}

func (s *Store) LoadCandidate() (Candidate, error) {
	return readJSON[Candidate](s.path("candidate.json"))
}

func (s *Store) SaveCandidate(c Candidate) error {
	return writeJSON(s.path("candidate.json"), c)
}

func (s *Store) SaveReport(r ReviewReport) error {
	return writeJSON(s.path("reviews", r.ID+".json"), r)
}

func (s *Store) LoadReport(id string) (ReviewReport, error) {
	return readJSON[ReviewReport](s.path("reviews", id+".json"))
}

func (s *Store) ListReports() ([]ReviewReport, error) {
	dir := s.path("reviews")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var reports []ReviewReport
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		r, err := readJSON[ReviewReport](filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		reports = append(reports, r)
	}
	return reports, nil
}

func (s *Store) SaveManifest(m Manifest) error {
	if err := writeJSON(s.path("manifests", m.ManifestID+".json"), m); err != nil {
		return err
	}
	return writeJSON(s.path("manifests", "current.json"), m)
}

func (s *Store) LoadManifest(id string) (Manifest, error) {
	if id == "current" {
		return readJSON[Manifest](s.path("manifests", "current.json"))
	}
	return readJSON[Manifest](s.path("manifests", id+".json"))
}

func (s *Store) ListManifests() ([]Manifest, error) {
	dir := s.path("manifests")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var manifests []Manifest
	for _, e := range entries {
		if e.IsDir() || e.Name() == "current.json" || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		m, err := readJSON[Manifest](filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		manifests = append(manifests, m)
	}
	return manifests, nil
}
