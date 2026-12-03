package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// StateStore persists subtask states (including partial failures and
// cancellations) as JSON files, one per task plus a run summary.
type StateStore struct {
	dir string
}

func NewStateStore(dir string) (*StateStore, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("state store: %w", err)
	}
	return &StateStore{dir: dir}, nil
}

// Dir returns the directory the store writes into.
func (s *StateStore) Dir() string { return s.dir }

// SaveTask atomically writes the task state to <dir>/task-<id>.json.
func (s *StateStore) SaveTask(st TaskState) error {
	return s.writeJSON("task-"+st.ID+".json", st)
}

// SaveSummary atomically writes the merged run summary.
func (s *StateStore) SaveSummary(sum Summary) error {
	return s.writeJSON("summary.json", sum)
}

// LoadTask reads a persisted task state back in (used by the status
// pages and by tests to verify partial failure / cancel bookkeeping).
func (s *StateStore) LoadTask(id string) (TaskState, error) {
	var st TaskState
	data, err := os.ReadFile(filepath.Join(s.dir, "task-"+id+".json"))
	if err != nil {
		return st, err
	}
	return st, json.Unmarshal(data, &st)
}

func (s *StateStore) writeJSON(name string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(s.dir, "."+name+".tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.dir, name))
}
