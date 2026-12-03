// Package store persists the audit workspace as plain JSON files accessed
// with the Go 1.24 standard library:
//
//	<root>/registry/knowledge.json   sources + citation requests
//	<root>/mock/license_mock.json   local mock fixture (pages + suggestions)
//	<root>/audit/conflicts.json     conflict ledger (status/processing/history)
//	<root>/audit/exports.json       export ledger (status/processing/history)
//	<root>/reports/<run-id>.json    point-in-time audit reports
//	<root>/exports/<file>           exported JSON/CSV artifacts
//
// Every JSON mutation is written through temp-file + fsync + atomic rename.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/lsafjasf/20261204/licenseaudit/internal/model"
)

// ErrNotFound marks a missing record/file.
var ErrNotFound = errors.New("not found")

// ErrValidation marks an invalid request or state transition.
var ErrValidation = errors.New("validation failed")

// Store roots the JSON workspace on disk.
type Store struct {
	Root string
}

// New creates a Store rooted at root.
func New(root string) *Store { return &Store{Root: root} }

// Path helpers keep the on-disk layout in one place.
func (s *Store) RegistryPath() string    { return filepath.Join(s.Root, "registry", "knowledge.json") }
func (s *Store) MockFixturePath() string { return filepath.Join(s.Root, "mock", "license_mock.json") }
func (s *Store) ConflictsPath() string   { return filepath.Join(s.Root, "audit", "conflicts.json") }
func (s *Store) ExportsPath() string     { return filepath.Join(s.Root, "audit", "exports.json") }
func (s *Store) ReportsDir() string      { return filepath.Join(s.Root, "reports") }
func (s *Store) ExportsDir() string      { return filepath.Join(s.Root, "exports") }

// ReportPath returns the report file for a run id.
func (s *Store) ReportPath(runID string) string {
	return filepath.Join(s.ReportsDir(), runID+".json")
}

// ExportPath returns the absolute artifact path for a stored file name.
func (s *Store) ExportPath(fileName string) string {
	return filepath.Join(s.ExportsDir(), filepath.Base(fileName))
}

// EnsureDirs creates the workspace directory tree.
func (s *Store) EnsureDirs() error {
	dirs := []string{
		filepath.Dir(s.RegistryPath()),
		filepath.Dir(s.MockFixturePath()),
		filepath.Dir(s.ConflictsPath()),
		filepath.Dir(s.ExportsPath()),
		s.ReportsDir(),
		s.ExportsDir(),
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}
	}
	return nil
}

// WriteJSONAtomic marshals v indented and atomically replaces path.
func WriteJSONAtomic(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("mkdir for %s: %w", path, err)
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal %s: %w", path, err)
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*.json")
	if err != nil {
		return fmt.Errorf("temp file for %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp %s: %w", path, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp %s: %w", path, err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp %s: %w", path, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}

// ReadJSON loads a JSON file.
func ReadJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	return nil
}

// IsNotExist reports whether err is a missing-file error.
func IsNotExist(err error) bool { return errors.Is(err, os.ErrNotExist) }

// LoadRegistry reads the seeded source/citation registry.
func (s *Store) LoadRegistry() (*model.Registry, error) {
	var reg model.Registry
	if err := ReadJSON(s.RegistryPath(), &reg); err != nil {
		return nil, fmt.Errorf("load registry: %w", err)
	}
	return &reg, nil
}

// SaveRegistry persists the registry (used after resolution updates).
func (s *Store) SaveRegistry(reg *model.Registry) error {
	return WriteJSONAtomic(s.RegistryPath(), reg)
}

// LoadConflicts reads the conflict ledger; a missing file yields an empty
// ledger rather than an error.
func (s *Store) LoadConflicts() (*model.ConflictLedger, error) {
	var ledger model.ConflictLedger
	err := ReadJSON(s.ConflictsPath(), &ledger)
	if errors.Is(err, os.ErrNotExist) {
		return &model.ConflictLedger{Version: 1, Conflicts: []model.ConflictRecord{}}, nil
	}
	if err != nil {
		return nil, err
	}
	if ledger.Conflicts == nil {
		ledger.Conflicts = []model.ConflictRecord{}
	}
	return &ledger, nil
}

// SaveConflicts persists the conflict ledger atomically.
func (s *Store) SaveConflicts(ledger *model.ConflictLedger) error {
	ledger.Version = 1
	return WriteJSONAtomic(s.ConflictsPath(), ledger)
}

// LoadExports reads the export ledger; a missing file yields an empty ledger.
func (s *Store) LoadExports() (*model.ExportLedger, error) {
	var ledger model.ExportLedger
	err := ReadJSON(s.ExportsPath(), &ledger)
	if errors.Is(err, os.ErrNotExist) {
		return &model.ExportLedger{Version: 1, Exports: []model.ExportRecord{}}, nil
	}
	if err != nil {
		return nil, err
	}
	if ledger.Exports == nil {
		ledger.Exports = []model.ExportRecord{}
	}
	return &ledger, nil
}

// SaveExports persists the export ledger atomically.
func (s *Store) SaveExports(ledger *model.ExportLedger) error {
	ledger.Version = 1
	return WriteJSONAtomic(s.ExportsPath(), ledger)
}

// WriteReport persists a point-in-time audit report.
func (s *Store) WriteReport(report *model.AuditReport) error {
	return WriteJSONAtomic(s.ReportPath(report.RunID), report)
}

// ReadExportArtifact returns the bytes of a stored export file.
func (s *Store) ReadExportArtifact(fileName string) ([]byte, error) {
	data, err := os.ReadFile(s.ExportPath(fileName))
	if err != nil {
		return nil, fmt.Errorf("%w: export artifact %s: %v", ErrNotFound, fileName, err)
	}
	return data, nil
}

// WriteExportArtifact writes rendered export bytes into the exports dir.
func (s *Store) WriteExportArtifact(fileName string, data []byte) (string, error) {
	if err := os.MkdirAll(s.ExportsDir(), 0o755); err != nil {
		return "", fmt.Errorf("create exports dir: %w", err)
	}
	path := s.ExportPath(fileName)
	tmp, err := os.CreateTemp(s.ExportsDir(), ".tmp-export-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return "", err
	}
	return path, nil
}
