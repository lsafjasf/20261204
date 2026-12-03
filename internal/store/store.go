// Package store persists the local mock index workspace: corpus documents,
// desired topology, live manifest, segment fragments and the active pointer.
// Everything is plain JSON files accessed with the Go standard library.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/lsafjasf/20261204/indexhealth/internal/model"
)

// Store roots the workspace on disk.
type Store struct {
	Root string
}

// New creates a Store rooted at root.
func New(root string) *Store {
	return &Store{Root: root}
}

// Path helpers keep the on-disk layout in one place.
func (s *Store) CorpusDir() string    { return filepath.Join(s.Root, "corpus", "docs") }
func (s *Store) TopologyPath() string { return filepath.Join(s.Root, "corpus", "topology.json") }
func (s *Store) MockFixturePath() string {
	return filepath.Join(s.Root, "mock", "content_compare.json")
}
func (s *Store) IndexDir() string     { return filepath.Join(s.Root, "index") }
func (s *Store) ManifestPath() string { return filepath.Join(s.IndexDir(), "manifest.json") }
func (s *Store) SegmentsDir() string  { return filepath.Join(s.IndexDir(), "segments") }
func (s *Store) ActivePath() string   { return filepath.Join(s.Root, "state", "active.json") }

func (s *Store) SegmentPath(id string) string {
	return filepath.Join(s.SegmentsDir(), id+".seg.json")
}

// EnsureDirs creates the workspace directory tree.
func (s *Store) EnsureDirs() error {
	for _, dir := range []string{s.CorpusDir(), filepath.Dir(s.TopologyPath()),
		filepath.Dir(s.MockFixturePath()), s.SegmentsDir(), filepath.Dir(s.ActivePath())} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}
	}
	return nil
}

// WriteJSONAtomic marshals v and atomically replaces path via temp+rename.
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
		tmp.Close()
		return fmt.Errorf("write temp %s: %w", path, err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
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

// ReadJSON loads a JSON file. A missing file returns (nil, nil) style via
// ErrNotFound wrappers for callers that need to distinguish absence.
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

// IsNotExist reports whether an error is a missing-file error.
func IsNotExist(err error) bool { return errors.Is(err, os.ErrNotExist) }

// LoadDocuments reads every corpus document, sorted by id.
func (s *Store) LoadDocuments() ([]model.Document, error) {
	entries, err := os.ReadDir(s.CorpusDir())
	if err != nil {
		return nil, fmt.Errorf("read corpus dir: %w", err)
	}
	docs := make([]model.Document, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		var doc model.Document
		if err := ReadJSON(filepath.Join(s.CorpusDir(), entry.Name()), &doc); err != nil {
			return nil, err
		}
		docs = append(docs, doc)
	}
	sort.Slice(docs, func(i, j int) bool { return docs[i].ID < docs[j].ID })
	return docs, nil
}

// SaveDocument writes one corpus document.
func (s *Store) SaveDocument(doc model.Document) error {
	return WriteJSONAtomic(filepath.Join(s.CorpusDir(), doc.ID+".json"), doc)
}

// LoadTopology reads the desired shard/segment topology.
func (s *Store) LoadTopology() (*model.Topology, error) {
	var topo model.Topology
	if err := ReadJSON(s.TopologyPath(), &topo); err != nil {
		return nil, fmt.Errorf("load topology: %w", err)
	}
	return &topo, nil
}

// SaveTopology persists the topology.
func (s *Store) SaveTopology(topo *model.Topology) error {
	return WriteJSONAtomic(s.TopologyPath(), topo)
}
