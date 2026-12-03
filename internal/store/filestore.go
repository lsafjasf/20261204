// Package store persists takeover data to plain JSON files on disk.
// Every collection lives in its own JSON file; writes are atomic
// (write-temp then rename) and synced so a crash never leaves a
// half-written file. Only the Go standard library is used.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Collection names map one-to-one to JSON files inside the data directory.
const (
	ColSessions  = "sessions"
	ColActions   = "completed_actions"
	ColFailures  = "failure_reasons"
	ColApprovals = "pending_approvals"
	ColHandovers = "handover_records"
)

// FileStore is a mutex-guarded collection of JSON files.
type FileStore struct {
	dir string
	mu  sync.RWMutex
}

// New creates a FileStore rooted at dir, creating the directory if needed.
func New(dir string) (*FileStore, error) {
	if dir == "" {
		return nil, errors.New("store: data directory must not be empty")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("store: create data dir: %w", err)
	}
	return &FileStore{dir: dir}, nil
}

func (s *FileStore) path(collection string) string {
	return filepath.Join(s.dir, collection+".json")
}

// Lock / Unlock expose the guard so the service can keep a multi-file
// mutation atomic relative to concurrent callers.
func (s *FileStore) Lock()   { s.mu.Lock() }
func (s *FileStore) Unlock() { s.mu.Unlock() }

// RLock / RUnlock expose the read guard for read-only snapshots.
func (s *FileStore) RLock()   { s.mu.RLock() }
func (s *FileStore) RUnlock() { s.mu.RUnlock() }

// Load reads a collection into out. A missing file yields an empty
// collection rather than an error.
func (s *FileStore) Load(collection string, out any) error {
	data, err := os.ReadFile(s.path(collection))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: read %s: %w", collection, err)
	}
	if len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("store: parse %s: %w", collection, err)
	}
	return nil
}

// Save atomically writes value to the collection's JSON file.
func (s *FileStore) Save(collection string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("store: encode %s: %w", collection, err)
	}
	target := s.path(collection)
	tmp, err := os.CreateTemp(s.dir, collection+".*.tmp")
	if err != nil {
		return fmt.Errorf("store: temp %s: %w", collection, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("store: write %s: %w", collection, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("store: sync %s: %w", collection, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("store: close %s: %w", collection, err)
	}
	if err := os.Rename(tmpName, target); err != nil {
		return fmt.Errorf("store: rename %s: %w", collection, err)
	}
	return nil
}
