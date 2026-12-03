// Package store persists every handover collection to its own JSON file.
// Writes are atomic (temp file + fsync + rename) so a crash never leaves a
// half-written document. Only the Go standard library is used.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Collection names map one-to-one to JSON files inside the data directory.
const (
	ColSessions      = "sessions"
	ColGoals         = "goals"
	ColContext       = "contexts"
	ColMemories      = "memories"
	ColCheckpoints   = "checkpoints"
	ColPermissions   = "permissions"
	ColPackages      = "packages"
	ColConfirmations = "confirmations"
	ColRestores      = "restores"
	ColAudit         = "audit"
)

// Collections lists every persisted JSON collection in stable order.
var Collections = []string{
	ColSessions, ColGoals, ColContext, ColMemories, ColCheckpoints,
	ColPermissions, ColPackages, ColConfirmations, ColRestores, ColAudit,
}

// FileStore is a mutex-guarded collection of JSON files.
type FileStore struct {
	dir string
	mu  sync.RWMutex
}

// New creates a FileStore rooted at dir, creating it if needed.
func New(dir string) (*FileStore, error) {
	if dir == "" {
		return nil, errors.New("store: data directory must not be empty")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("store: create data dir: %w", err)
	}
	return &FileStore{dir: dir}, nil
}

// Dir returns the data directory.
func (s *FileStore) Dir() string { return s.dir }

func (s *FileStore) path(collection string) string {
	return filepath.Join(s.dir, collection+".json")
}

// Lock / Unlock expose the write guard so the service can keep a multi-file
// mutation atomic relative to concurrent callers.
func (s *FileStore) Lock()   { s.mu.Lock() }
func (s *FileStore) Unlock() { s.mu.Unlock() }

// RLock / RUnlock expose the read guard.
func (s *FileStore) RLock()   { s.mu.RLock() }
func (s *FileStore) RUnlock() { s.mu.RUnlock() }

// Load reads a collection into out. A missing file yields no error and leaves
// out at its zero value.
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
	data = append(data, '\n')
	target := s.path(collection)
	tmp, err := os.CreateTemp(s.dir, collection+".*.tmp")
	if err != nil {
		return fmt.Errorf("store: temp %s: %w", collection, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("store: write %s: %w", collection, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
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

// FileInfo describes one persisted JSON file for diagnostics.
type FileInfo struct {
	Collection string `json:"collection"`
	File       string `json:"file"`
	Exists     bool   `json:"exists"`
	Bytes      int64  `json:"bytes"`
	ModTime    string `json:"modTime,omitempty"`
}

// Manifest returns on-disk metadata for every collection file.
func (s *FileStore) Manifest() []FileInfo {
	infos := make([]FileInfo, 0, len(Collections))
	for _, col := range Collections {
		info := FileInfo{Collection: col, File: col + ".json"}
		if st, err := os.Stat(s.path(col)); err == nil {
			info.Exists = true
			info.Bytes = st.Size()
			info.ModTime = st.ModTime().UTC().Format(time.RFC3339Nano)
		}
		infos = append(infos, info)
	}
	return infos
}
