// Package store persists workflow state to local JSON files.
//
// File layout under the data directory:
//   - definitions/<workflow>-v<n>.json : immutable version snapshots
//   - instances.json                    : current runtime instances
//   - manual_tasks.json                 : manual queue
//   - simulations.json                  : migration state-difference reports
//   - meta.json                         : workflow registry and latest version
//   - history.jsonl                     : append-only run history (never rewritten)
package store

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"wfupgrade/internal/types"
)

var ErrSnapshotExists = errors.New("definition snapshot already exists and is immutable")

type meta struct {
	LatestVersions map[string]int `json:"latestVersions"`
}

// Store is a file-backed, mutex-guarded persistence layer.
type Store struct {
	dir string
	mu  sync.RWMutex

	definitions map[string]map[int]types.Definition
	instances   map[string]*types.Instance
	tasks       map[string]types.ManualTask
	simulations map[string]types.MigrationSimulation
	latest      map[string]int

	historySeq int64
}

// New opens (or initializes) a store rooted at dir.
func New(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "definitions"), 0o755); err != nil {
		return nil, err
	}
	s := &Store{
		dir:         dir,
		definitions: map[string]map[int]types.Definition{},
		instances:   map[string]*types.Instance{},
		tasks:       map[string]types.ManualTask{},
		simulations: map[string]types.MigrationSimulation{},
		latest:      map[string]int{},
	}
	if err := s.loadMeta(); err != nil {
		return nil, err
	}
	if err := s.loadDefinitions(); err != nil {
		return nil, err
	}
	if err := s.loadJSONFile("instances.json", &s.instances); err != nil {
		return nil, err
	}
	if err := s.loadJSONFile("manual_tasks.json", &s.tasks); err != nil {
		return nil, err
	}
	if err := s.loadJSONFile("simulations.json", &s.simulations); err != nil {
		return nil, err
	}
	seq, err := s.scanHistorySeq()
	if err != nil {
		return nil, err
	}
	s.historySeq = seq
	return s, nil
}

func (s *Store) loadMeta() error {
	path := filepath.Join(s.dir, "meta.json")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var loaded meta
	if err := json.Unmarshal(data, &loaded); err != nil {
		return err
	}
	if loaded.LatestVersions != nil {
		s.latest = loaded.LatestVersions
	}
	return nil
}

func (s *Store) loadDefinitions() error {
	entries, err := os.ReadDir(filepath.Join(s.dir, "definitions"))
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.dir, "definitions", entry.Name()))
		if err != nil {
			return err
		}
		var definition types.Definition
		if err := json.Unmarshal(data, &definition); err != nil {
			return fmt.Errorf("parse snapshot %s: %w", entry.Name(), err)
		}
		if s.definitions[definition.ID] == nil {
			s.definitions[definition.ID] = map[int]types.Definition{}
		}
		s.definitions[definition.ID][definition.Version] = definition
	}
	return nil
}

func (s *Store) loadJSONFile(name string, target any) error {
	path := filepath.Join(s.dir, name)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, target)
}

func (s *Store) scanHistorySeq() (int64, error) {
	path := filepath.Join(s.dir, "history.jsonl")
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer file.Close()

	var last int64
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var event types.HistoryEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			return 0, err
		}
		if event.Seq > last {
			last = event.Seq
		}
	}
	return last, scanner.Err()
}

// writeJSON atomically replaces a JSON file via temp file + rename.
func (s *Store) writeJSON(name string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(s.dir, name)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func nowUTC() time.Time {
	return time.Now().UTC()
}

// SortedDefinitions lists every workflow ID known to the store.
func (s *Store) SortedWorkflows() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := make([]string, 0, len(s.latest))
	for id := range s.latest {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
