package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// Store persists registry data and isolation/rollback records as JSON
// files using only the standard library. Writes are atomic (tmp+rename).
type Store struct {
	mu   sync.Mutex
	dir  string
	data storeData
}

type storeData struct {
	Versions     []VersionConfig   `json:"versions"`
	Dependencies []Dependency      `json:"dependencies"`
	Plans        []MigrationPlan   `json:"plans"`
	Isolations   []IsolationRecord `json:"isolations"`
	Rollbacks    []RollbackRecord  `json:"rollbacks"`
}

func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{dir: dir}
	b, err := os.ReadFile(s.path())
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.data); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) path() string { return filepath.Join(s.dir, "records.json") }

// save must be called with s.mu held.
func (s *Store) save() error {
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path())
}

// Update mutates the store under lock and persists atomically.
func (s *Store) Update(fn func(d *storeData) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := fn(&s.data); err != nil {
		return err
	}
	return s.save()
}

// View reads the store under lock.
func (s *Store) View(fn func(d *storeData)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.data)
}
