// Package store persists segmentation state as JSON files and enforces the
// rules around human-confirmed boundaries and coordinate-preserving fixes.
package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"docchunker/internal/docchunker"
	"docchunker/internal/evidence"
)

var (
	ErrNotFound        = errors.New("store: not found")
	ErrConfirmed       = errors.New("store: boundary already human-confirmed")
	ErrInvalidBoundary = errors.New("store: boundary outside source text")
)

const (
	fileSource      = "source.md"
	fileBlocks      = "blocks.json"
	fileBoundaries  = "boundaries.json"
	fileCorrections = "corrections.json"
	fileEvidence    = "evidence.json"
)

// ConfirmedBoundary is a human-acknowledged edge that re-segmentation must
// never overwrite.
type ConfirmedBoundary struct {
	Offset      int    `json:"offset"`
	Line        int    `json:"line"`
	Column      int    `json:"column"`
	BlockID     string `json:"blockId"`
	Edge        string `json:"edge"`
	Kind        string `json:"kind"`
	ConfirmedAt string `json:"confirmedAt"`
}

// Correction is an applied boundary fix. Original coordinates are retained.
type Correction struct {
	ID          string          `json:"id"`
	BlockID     string          `json:"blockId"`
	OldBoundary docchunker.Span `json:"oldBoundary"`
	NewBoundary docchunker.Span `json:"newBoundary"`
	Reason      string          `json:"reason"`
	AppliedAt   string          `json:"appliedAt"`
}

// ProjectState is the full on-disk representation of one segmentation run.
type ProjectState struct {
	SourceName  string                        `json:"sourceName"`
	SourceText  string                        `json:"sourceText"`
	Blocks      []docchunker.Block            `json:"blocks"`
	Boundaries  []ConfirmedBoundary           `json:"boundaries"`
	Corrections []Correction                  `json:"corrections"`
	Evidence    []evidence.CrossBlockEvidence `json:"evidence"`
	Report      docchunker.VerificationReport `json:"report"`
}

// Store manages a single project directory with a read/write mutex.
type Store struct {
	dir string
	mu  sync.RWMutex
}

func New(dir string) *Store {
	return &Store{dir: dir}
}

func (s *Store) Dir() string { return s.dir }

func (s *Store) ensureDir() error {
	return os.MkdirAll(s.dir, 0o755)
}

func writeJSON(path string, v any) error {
	tmp := path + ".tmp"
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// Exists reports whether a project has been initialized on disk.
func (s *Store) Exists() bool {
	_, err := os.Stat(filepath.Join(s.dir, fileBlocks))
	return err == nil
}

// Save writes every JSON artifact; block coordinates and human boundaries
// live in their own files per the project contract.
func (s *Store) Save(st *ProjectState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureDir(); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(s.dir, fileSource), []byte(st.SourceText), 0o644); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(s.dir, fileBlocks), st.Blocks); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(s.dir, fileBoundaries), st.Boundaries); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(s.dir, fileCorrections), st.Corrections); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(s.dir, fileEvidence), st.Evidence); err != nil {
		return err
	}
	return nil
}

// Load reads the project state back from the JSON files.
func (s *Store) Load() (*ProjectState, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := &ProjectState{}
	if err := readJSON(filepath.Join(s.dir, fileBlocks), &st.Blocks); err != nil {
		return nil, err
	}
	_ = readJSON(filepath.Join(s.dir, fileBoundaries), &st.Boundaries)
	_ = readJSON(filepath.Join(s.dir, fileCorrections), &st.Corrections)
	_ = readJSON(filepath.Join(s.dir, fileEvidence), &st.Evidence)
	if data, err := os.ReadFile(filepath.Join(s.dir, fileSource)); err == nil {
		st.SourceText = string(data)
	}
	return st, nil
}

// boundaryKey keeps the confirmed set sorted for stable JSON output.
func boundaryKey(b ConfirmedBoundary) int { return b.Offset }

func sortBoundaries(bs []ConfirmedBoundary) {
	sort.Slice(bs, func(i, j int) bool { return boundaryKey(bs[i]) < boundaryKey(bs[j]) })
}
