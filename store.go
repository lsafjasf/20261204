package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Store 从 JSON 文件加载脱敏事件与 Trace；文件变更（mtime/大小）后自动重载，
// 因此日志更新后任何查询都会基于最新数据重新计算。
type Store struct {
	dir string

	mu        sync.RWMutex
	events    []Event
	traces    map[string]Trace
	finger    string
	fileState string
}

func NewStore(dir string) *Store {
	return &Store{dir: dir, traces: map[string]Trace{}}
}

func (s *Store) stateOf(names ...string) string {
	var out string
	for _, n := range names {
		if st, err := os.Stat(filepath.Join(s.dir, n)); err == nil {
			out += fmt.Sprintf("%s:%d:%d;", n, st.ModTime().UnixNano(), st.Size())
		}
	}
	return out
}

// reloadIfChanged 在日志文件更新时重新加载，保证查询结果重新计算。
func (s *Store) reloadIfChanged() error {
	state := s.stateOf("events.json", "traces.json")
	s.mu.RLock()
	fresh := state == s.fileState && s.fileState != ""
	s.mu.RUnlock()
	if fresh {
		return nil
	}

	events, err := readJSONFile[[]Event](filepath.Join(s.dir, "events.json"))
	if err != nil {
		return err
	}
	traces, err := readJSONFile[[]Trace](filepath.Join(s.dir, "traces.json"))
	if err != nil {
		return err
	}
	tm := make(map[string]Trace, len(traces))
	for _, t := range traces {
		tm[t.ID] = t
	}
	h := sha256.New()
	for _, e := range events {
		fmt.Fprintf(h, "%s|%s|%s|%s|%s\n", e.ID, e.Timestamp, e.Caller, e.Tool, e.Risk)
	}

	s.mu.Lock()
	s.events = events
	s.traces = tm
	s.finger = hex.EncodeToString(h.Sum(nil))[:12]
	s.fileState = state
	s.mu.Unlock()
	return nil
}

func (s *Store) snapshot() ([]Event, map[string]Trace, string, error) {
	if err := s.reloadIfChanged(); err != nil {
		return nil, nil, "", err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.events, s.traces, s.finger, nil
}

func readJSONFile[T any](path string) (T, error) {
	var v T
	b, err := os.ReadFile(path)
	if err != nil {
		return v, fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return v, fmt.Errorf("parse %s: %w", path, err)
	}
	return v, nil
}

// SavedQueryStore 持久化保存的查询（仅存问题与计划，不缓存结果）。
type SavedQueryStore struct {
	path string
	mu   sync.Mutex
}

func NewSavedQueryStore(path string) *SavedQueryStore {
	return &SavedQueryStore{path: path}
}

func (q *SavedQueryStore) List() ([]SavedQuery, error) {
	qs, err := readJSONFile[[]SavedQuery](q.path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	return qs, err
}

func (q *SavedQueryStore) Add(sq SavedQuery) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	qs, _ := q.List()
	qs = append(qs, sq)
	b, err := json.MarshalIndent(qs, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(q.path, b, 0o644)
}

func (q *SavedQueryStore) Get(id string) (SavedQuery, bool, error) {
	qs, err := q.List()
	if err != nil {
		return SavedQuery{}, false, err
	}
	for _, sq := range qs {
		if sq.ID == id {
			return sq, true, nil
		}
	}
	return SavedQuery{}, false, nil
}

