// Package store persists run state, per-hop evidence and undo records to
// JSON files. One run maps to one directory so every artifact is readable
// directly from disk as an archive.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/lsafjasf/20261204/retrieval/internal/model"
)

var ErrNotFound = errors.New("run not found")

// Store is a file-backed JSON archive.
type Store struct {
	root string
}

func New(root string) (*Store, error) {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fmt.Errorf("create store root: %w", err)
	}
	return &Store{root: root}, nil
}

func (s *Store) dir(runID string) string {
	return filepath.Join(s.root, runID)
}

func (s *Store) runFile(runID string) string {
	return filepath.Join(s.dir(runID), "run.json")
}

// Create writes a brand-new run and returns ErrNotFound-free existence.
func (s *Store) Create(run *model.Run) error {
	if err := os.MkdirAll(s.dir(run.ID), 0o755); err != nil {
		return err
	}
	return s.writeJSON(s.runFile(run.ID), run)
}

// Get loads a run.
func (s *Store) Get(runID string) (*model.Run, error) {
	data, err := os.ReadFile(s.runFile(runID))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, runID)
	} else if err != nil {
		return nil, err
	}
	var run model.Run
	if err := json.Unmarshal(data, &run); err != nil {
		return nil, fmt.Errorf("decode run %s: %w", runID, err)
	}
	return &run, nil
}

// Save overwrites the run atomically and appends hop/undo archive files.
func (s *Store) Save(run *model.Run) error {
	if err := s.writeJSON(s.runFile(run.ID), run); err != nil {
		return err
	}
	if err := s.writeJSON(filepath.Join(s.dir(run.ID), "hops.json"), run.Hops); err != nil {
		return err
	}
	return s.writeJSON(filepath.Join(s.dir(run.ID), "undos.json"), run.Undos)
}

// List returns the archived run IDs in lexical order.
func (s *Store) List() ([]string, error) {
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			ids = append(ids, entry.Name())
		}
	}
	slices.Sort(ids)
	return ids, nil
}

func (s *Store) writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
