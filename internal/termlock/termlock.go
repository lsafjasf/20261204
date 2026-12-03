// Package termlock persists user-locked term translations to a JSON file.
// Every lock records the glossary version it was taken against, so a later
// glossary change can be flagged as a stale lock in the API and UI.
package termlock

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"xling/internal/langdetect"
)

// Lock is one locked translation decision.
type Lock struct {
	Term            string          `json:"term"`
	Source          langdetect.Code `json:"source"`
	Target          langdetect.Code `json:"target"`
	LockedText      string          `json:"lockedText"`
	GlossaryVersion string          `json:"glossaryVersion"`
	CreatedAt       time.Time       `json:"createdAt"`
	UpdatedAt       time.Time       `json:"updatedAt"`
}

// File is the on-disk JSON shape.
type File struct {
	SchemaVersion int    `json:"schemaVersion"`
	Locks         []Lock `json:"locks"`
}

// Store is a mutex-guarded lock repository backed by one JSON file.
type Store struct {
	mu   sync.RWMutex
	path string
	file File
}

const currentSchemaVersion = 1

// ErrNotFound is returned when no lock matches the given key.
var ErrNotFound = errors.New("term lock not found")

// Load reads the JSON file. A missing file yields an empty store, so a fresh
// checkout works without a pre-existing data file.
func Load(path string) (*Store, error) {
	store := &Store{path: path, file: File{SchemaVersion: currentSchemaVersion}}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read term lock file: %w", err)
	}
	if err := json.Unmarshal(raw, &store.file); err != nil {
		return nil, fmt.Errorf("parse term lock file: %w", err)
	}
	if store.file.SchemaVersion != currentSchemaVersion {
		return nil, fmt.Errorf("unsupported term lock schema version %d", store.file.SchemaVersion)
	}
	return store, nil
}

// Upsert creates or replaces the lock identified by term/source/target and
// stamps it with the current glossary version.
func (s *Store) Upsert(term string, source, target langdetect.Code, lockedText, glossaryVersion string, now time.Time) (Lock, error) {
	if term == "" || lockedText == "" || glossaryVersion == "" {
		return Lock{}, errors.New("term, lockedText and glossaryVersion are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.file.Locks {
		lock := &s.file.Locks[i]
		if lock.Term == term && lock.Source == source && lock.Target == target {
			lock.LockedText = lockedText
			lock.GlossaryVersion = glossaryVersion
			lock.UpdatedAt = now
			if err := s.persistLocked(); err != nil {
				return Lock{}, err
			}
			return *lock, nil
		}
	}

	lock := Lock{
		Term:            term,
		Source:          source,
		Target:          target,
		LockedText:      lockedText,
		GlossaryVersion: glossaryVersion,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	s.file.Locks = append(s.file.Locks, lock)
	if err := s.persistLocked(); err != nil {
		return Lock{}, err
	}
	return lock, nil
}

// Delete removes a lock. Missing locks return ErrNotFound.
func (s *Store) Delete(term string, source, target langdetect.Code) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := -1
	for i := range s.file.Locks {
		lock := &s.file.Locks[i]
		if lock.Term == term && lock.Source == source && lock.Target == target {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrNotFound
	}
	s.file.Locks = append(s.file.Locks[:idx], s.file.Locks[idx+1:]...)
	return s.persistLocked()
}

// Lookup returns the locked text for a term pair, if any.
func (s *Store) Lookup(term string, source, target langdetect.Code) (Lock, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, lock := range s.file.Locks {
		if lock.Term == term && lock.Source == source && lock.Target == target {
			return lock, true
		}
	}
	return Lock{}, false
}

// List returns all locks sorted by term for stable API output. currentVersion
// is used to mark locks whose recorded glossary version is stale.
func (s *Store) List(currentVersion string) []View {
	s.mu.RLock()
	defer s.mu.RUnlock()

	views := make([]View, 0, len(s.file.Locks))
	for _, lock := range s.file.Locks {
		views = append(views, View{Lock: lock, Stale: lock.GlossaryVersion != currentVersion})
	}
	sort.Slice(views, func(i, j int) bool {
		if views[i].Term != views[j].Term {
			return views[i].Term < views[j].Term
		}
		if views[i].Source != views[j].Source {
			return views[i].Source < views[j].Source
		}
		return views[i].Target < views[j].Target
	})
	return views
}

// View pairs a lock with its staleness flag for API serialization.
type View struct {
	Lock
	Stale bool `json:"stale"`
}

// persistLocked writes atomically: temp file in the same directory, then
// rename, so a crash never leaves a truncated JSON file.
func (s *Store) persistLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}
	raw, err := json.MarshalIndent(s.file, "", "  ")
	if err != nil {
		return fmt.Errorf("encode term locks: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return fmt.Errorf("write term lock temp file: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("commit term lock file: %w", err)
	}
	return nil
}
