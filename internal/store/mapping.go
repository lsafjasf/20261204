// Package store persists the document-to-vector-version mapping as a JSON
// file. Writes are atomic (temp file + rename) and guarded by a mutex so
// the HTTP handlers can safely update migration state concurrently.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"embedding-migration/internal/index"
)

// SchemaVersion is the mapping file format version.
const SchemaVersion = 1

// MappingFileName is the JSON file name inside the data directory.
const MappingFileName = "mapping.json"

// DocVersionRef records that one document has been indexed in one version.
type DocVersionRef struct {
	VersionID string    `json:"version_id"`
	ModelID   string    `json:"model_id"`
	Dim       int       `json:"dim"`
	IndexedAt time.Time `json:"indexed_at"`
}

// DocumentMapping is the persistent mapping of one document to the vector
// versions that contain it.
type DocumentMapping struct {
	ID       string                   `json:"id"`
	Title    string                   `json:"title"`
	TopicID  string                   `json:"topic_id"`
	GroupID  string                   `json:"group_id"`
	Versions map[string]DocVersionRef `json:"versions"`
}

// KPoint is one persisted recall cutoff summary.
type KPoint struct {
	K         int     `json:"k"`
	OldRecall float64 `json:"old_recall"`
	NewRecall float64 `json:"new_recall"`
	Delta     float64 `json:"delta"`
}

// RecallSummary is the persisted headline of the latest recall comparison.
type RecallSummary struct {
	GeneratedAt time.Time `json:"generated_at"`
	OldVersion  string    `json:"old_version"`
	NewVersion  string    `json:"new_version"`
	PrimaryK    int       `json:"primary_k"`
	OldRecall   float64   `json:"old_recall"`
	NewRecall   float64   `json:"new_recall"`
	Delta       float64   `json:"delta"`
	GatePass    bool      `json:"gate_pass"`
	PerK        []KPoint  `json:"per_k"`
}

// MigrationState tracks the migration workflow state.
type MigrationState struct {
	CompareAt  *time.Time     `json:"compare_at,omitempty"`
	RecallAt   *time.Time     `json:"recall_at,omitempty"`
	RebuiltAt  *time.Time     `json:"rebuilt_at,omitempty"`
	LastRecall *RecallSummary `json:"last_recall,omitempty"`
	GatePassed bool           `json:"gate_passed"`
}

// MappingFile is the on-disk JSON document.
type MappingFile struct {
	SchemaVersion int                        `json:"schema_version"`
	ActiveVersion string                     `json:"active_version"`
	UpdatedAt     time.Time                  `json:"updated_at"`
	Versions      []index.Meta               `json:"versions"`
	Documents     map[string]DocumentMapping `json:"documents"`
	Migration     *MigrationState            `json:"migration,omitempty"`
}

// Store owns the mapping JSON file.
type Store struct {
	path string
	mu   sync.Mutex
	m    *MappingFile
}

// Open loads (or initializes) the mapping file in dataDir.
func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	path := filepath.Join(dataDir, MappingFileName)
	s := &Store{path: path}
	raw, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		s.m = &MappingFile{
			SchemaVersion: SchemaVersion,
			UpdatedAt:     time.Now().UTC(),
			Documents:     make(map[string]DocumentMapping),
		}
	case err != nil:
		return nil, fmt.Errorf("read mapping %s: %w", path, err)
	default:
		var mf MappingFile
		if err := json.Unmarshal(raw, &mf); err != nil {
			return nil, fmt.Errorf("parse mapping %s: %w", path, err)
		}
		if mf.Documents == nil {
			mf.Documents = make(map[string]DocumentMapping)
		}
		if mf.SchemaVersion == 0 {
			mf.SchemaVersion = SchemaVersion
		}
		s.m = &mf
	}
	return s, nil
}

// Path returns the mapping file path.
func (s *Store) Path() string { return s.path }

// Get returns the current mapping pointer. Callers must not mutate it;
// use Update for changes.
func (s *Store) Get() *MappingFile {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m
}

// Snapshot returns a deep-ish copy safe to serialize to API clients.
func (s *Store) Snapshot() *MappingFile {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := json.Marshal(s.m)
	if err != nil {
		cp := *s.m
		return &cp
	}
	var cp MappingFile
	if err := json.Unmarshal(raw, &cp); err != nil {
		cp = *s.m
	}
	return &cp
}

// Update mutates the mapping under the lock and persists it atomically.
// The mutate callback receives the live mapping and must not retain the
// pointer beyond the call.
func (s *Store) Update(mutate func(m *MappingFile)) (*MappingFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	mutate(s.m)
	s.m.UpdatedAt = time.Now().UTC()
	if s.m.SchemaVersion == 0 {
		s.m.SchemaVersion = SchemaVersion
	}
	if s.m.Documents == nil {
		s.m.Documents = make(map[string]DocumentMapping)
	}
	if err := writeAtomicJSON(s.path, s.m); err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(s.m)
	var cp MappingFile
	_ = json.Unmarshal(raw, &cp)
	return &cp, nil
}

// writeAtomicJSON marshals v indentically and replaces path via temp+rename.
func writeAtomicJSON(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal mapping: %w", err)
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".mapping-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp mapping: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp mapping: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp mapping: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("replace mapping: %w", err)
	}
	return nil
}
