package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"knowledge-freshness/internal/model"
)

// File names used for JSON persistence.
const (
	StateFile       = "state.json"
	TasksFile       = "tasks.json"
	AffectedFile    = "affected_docs.json"
	IncrementalFile = "incremental_tasks.json"
	SourcesFile     = "sources.json"
)

// ErrNotFound is returned when a requested entity does not exist.
var ErrNotFound = errors.New("entity not found")

// Store persists all service state to JSON files on disk.
// Every mutation is followed by an atomic write, so a failed sync can
// never corrupt or delete the existing index.
type Store struct {
	mu   sync.Mutex
	dir  string
	data model.State
}

// New opens (or initializes) the JSON-backed store in dir.
func New(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	s := &Store{dir: dir}
	if err := s.load(); err != nil {
		return nil, err
	}
	s.ensureCounters()
	return s, nil
}

func (s *Store) ensureCounters() {
	if s.data.NextTaskID == 0 {
		s.data.NextTaskID = 1
	}
	if s.data.NextAffectedID == 0 {
		s.data.NextAffectedID = 1
	}
	if s.data.NextIncrementID == 0 {
		s.data.NextIncrementID = 1
	}
}

func (s *Store) load() error {
	path := filepath.Join(s.dir, StateFile)
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		s.data = model.State{
			Sources:     []*model.Source{},
			Documents:   []*model.Document{},
			Tasks:       []*model.SyncTask{},
			Affected:    []*model.AffectedDoc{},
			Incremental: []*model.IncrementalTask{},
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("read state: %w", err)
	}
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, &s.data); err != nil {
		return fmt.Errorf("decode state: %w", err)
	}
	return nil
}

// writeLocked flushes the whole state plus the entity-specific projection
// files. The caller must hold s.mu.
func (s *Store) writeLocked() error {
	if err := atomicWriteJSON(filepath.Join(s.dir, StateFile), s.data); err != nil {
		return err
	}
	if err := atomicWriteJSON(filepath.Join(s.dir, SourcesFile), s.data.Sources); err != nil {
		return err
	}
	if err := atomicWriteJSON(filepath.Join(s.dir, TasksFile), s.data.Tasks); err != nil {
		return err
	}
	if err := atomicWriteJSON(filepath.Join(s.dir, AffectedFile), s.data.Affected); err != nil {
		return err
	}
	if err := atomicWriteJSON(filepath.Join(s.dir, IncrementalFile), s.data.Incremental); err != nil {
		return err
	}
	return nil
}

func atomicWriteJSON(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", path, err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("commit %s: %w", path, err)
	}
	return nil
}

// Snapshot returns a deep-ish copy of the state safe for callers to read
// without holding the store lock.
func (s *Store) Snapshot() model.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneState(s.data)
}

// Dir returns the directory backing the JSON files.
func (s *Store) Dir() string {
	return s.dir
}

// Mutate runs fn under the store lock and atomically persists the result.
func (s *Store) Mutate(fn func(state *model.State) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := fn(&s.data); err != nil {
		return err
	}
	return s.writeLocked()
}

// NextTaskID allocates a sequential sync task number.
func (s *Store) NextTaskID() (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.data.NextTaskID
	s.data.NextTaskID++
	if err := s.writeLocked(); err != nil {
		return 0, err
	}
	return id, nil
}

// NextAffectedID allocates an affected-document record number.
func (s *Store) NextAffectedID() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.data.NextAffectedID
	s.data.NextAffectedID++
	return id
}

// NextIncrementID allocates an incremental backfill task number.
func (s *Store) NextIncrementID() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.data.NextIncrementID
	s.data.NextIncrementID++
	return id
}

func cloneState(in model.State) model.State {
	out := in
	out.Sources = make([]*model.Source, len(in.Sources))
	for i, src := range in.Sources {
		copy := *src
		out.Sources[i] = &copy
	}
	out.Documents = make([]*model.Document, len(in.Documents))
	for i, doc := range in.Documents {
		copy := *doc
		out.Documents[i] = &copy
	}
	out.Tasks = make([]*model.SyncTask, len(in.Tasks))
	for i, task := range in.Tasks {
		copy := *task
		out.Tasks[i] = &copy
	}
	out.Affected = make([]*model.AffectedDoc, len(in.Affected))
	for i, affected := range in.Affected {
		copy := *affected
		copy.Suggestions = append([]model.Suggestion(nil), affected.Suggestions...)
		out.Affected[i] = &copy
	}
	out.Incremental = make([]*model.IncrementalTask, len(in.Incremental))
	for i, inc := range in.Incremental {
		copy := *inc
		out.Incremental[i] = &copy
	}
	return out
}
