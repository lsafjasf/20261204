package memory

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Data layout under a data root:
//
//	state.json
//	legacy-snapshots/snap_<id>.json      frozen local-mock snapshots
//	exports/exp_<id>.json                export packages
//	archive/runs/mig_<id>.json           migration run records
//	archive/conflicts/v2/mig_<id>.json   versioned conflict archives
//	archive/rollback/v2/mig_<id>.json    versioned rollback snapshots
//	archive/imports/v2/imp_<id>.json     import reports (audit trail)
const (
	stateFile          = "state.json"
	legacyDir          = "legacy-snapshots"
	exportsDir         = "exports"
	runsDir            = "archive/runs"
	conflictsDirV2     = "archive/conflicts/v2"
	rollbackDirV2      = "archive/rollback/v2"
	importsDirV2       = "archive/imports/v2"
	legacySnapshotName = "snap_legacy_seed_20261204.json"
	legacySnapshotID   = "snap_legacy_seed_20261204"
)

// ErrNotFound is returned when a memory/run does not exist.
var ErrNotFound = errors.New("memory: not found")

// Store is a mutex-guarded JSON file store rooted at DataDir.
type Store struct {
	dataDir string
	mu      sync.Mutex
	state   State
	loaded  bool
}

// NewStore opens (or initializes) the store at dataDir.
func NewStore(dataDir string) (*Store, error) {
	if dataDir == "" {
		dataDir = "."
	}
	s := &Store{dataDir: dataDir}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("memory: create data dir: %w", err)
	}
	if err := s.loadState(); err != nil {
		return nil, err
	}
	return s, nil
}

// DataDir returns the rooted data directory.
func (s *Store) DataDir() string { return s.dataDir }

func (s *Store) path(elem ...string) string {
	return filepath.Join(append([]string{s.dataDir}, elem...)...)
}

func (s *Store) rel(path string) string {
	rel, err := filepath.Rel(s.dataDir, path)
	if err != nil {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(rel)
}

func (s *Store) loadState() error {
	raw, err := os.ReadFile(s.path(stateFile))
	if errors.Is(err, os.ErrNotExist) {
		s.state = State{Memories: []Memory{}, Tombstones: []Tombstone{}}
		s.loaded = true
		return nil
	}
	if err != nil {
		return fmt.Errorf("memory: read state: %w", err)
	}
	var st State
	if err := json.Unmarshal(raw, &st); err != nil {
		return fmt.Errorf("memory: parse state.json: %w", err)
	}
	if st.Memories == nil {
		st.Memories = []Memory{}
	}
	if st.Tombstones == nil {
		st.Tombstones = []Tombstone{}
	}
	s.state = st
	s.loaded = true
	return nil
}

// StateSnapshot returns a deep copy of the current state.
func (s *Store) StateSnapshot() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneState(s.state)
}

// withState runs fn against the live state under the lock and persists the
// result when fn returns nil.
func (s *Store) withState(fn func(*State) error) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := fn(&s.state); err != nil {
		return cloneState(s.state), err
	}
	s.state.UpdatedAt = timestamp()
	if err := s.writeJSONAtomic(s.path(stateFile), s.state); err != nil {
		return cloneState(s.state), err
	}
	return cloneState(s.state), nil
}

// replaceStateLocked overwrites the whole state (used by rollback). The caller
// must hold s.mu (via withState or the Rollback method).
func (s *Store) replaceState(next State) error {
	if next.Memories == nil {
		next.Memories = []Memory{}
	}
	if next.Tombstones == nil {
		next.Tombstones = []Tombstone{}
	}
	next.UpdatedAt = timestamp()
	s.state = next
	return s.writeJSONAtomic(s.path(stateFile), s.state)
}

// writeJSONAtomic pretty-prints v to path via a temp file + rename.
func (s *Store) writeJSONAtomic(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("memory: mkdir %s: %w", filepath.Dir(path), err)
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("memory: marshal %s: %w", path, err)
	}
	raw = append(raw, '\n')
	tmp := path + ".tmp-" + newID("w", 4)
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return fmt.Errorf("memory: write %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("memory: rename %s: %w", path, err)
	}
	return nil
}

// WriteJSON is the exported archive writer.
func (s *Store) WriteJSON(relPath string, v any) (string, error) {
	full := s.path(filepath.FromSlash(relPath))
	if err := s.writeJSONAtomic(full, v); err != nil {
		return "", err
	}
	return s.rel(full), nil
}

// ReadJSON reads a JSON file relative to the data root.
func (s *Store) ReadJSON(relPath string, v any) error {
	raw, err := os.ReadFile(s.path(filepath.FromSlash(relPath)))
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

func cloneState(in State) State {
	out := in
	out.Memories = append([]Memory(nil), in.Memories...)
	for i := range out.Memories {
		out.Memories[i].Sources = append([]SourceRef(nil), in.Memories[i].Sources...)
		out.Memories[i].Tags = append([]string(nil), in.Memories[i].Tags...)
	}
	out.Tombstones = append([]Tombstone(nil), in.Tombstones...)
	return out
}

func findMemory(st *State, id string) (int, *Memory) {
	for i := range st.Memories {
		if st.Memories[i].ID == id {
			return i, &st.Memories[i]
		}
	}
	return -1, nil
}

func findTombstone(st *State, id string) (int, *Tombstone) {
	for i := range st.Tombstones {
		if st.Tombstones[i].MemoryID == id {
			return i, &st.Tombstones[i]
		}
	}
	return -1, nil
}

// ListArchiveFiles enumerates the JSON artifacts under the data root.
func (s *Store) ListArchiveFiles() ([]ArchiveFile, error) {
	var files []ArchiveFile
	err := filepath.WalkDir(s.dataDir, func(full string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".json") {
			return nil
		}
		rel := s.rel(full)
		info, err := d.Info()
		if err != nil {
			return err
		}
		kind, version := classifyArchivePath(rel)
		files = append(files, ArchiveFile{
			Path:    rel,
			Kind:    kind,
			Version: version,
			Size:    info.Size(),
			ModTime: info.ModTime().UTC().Format(timeRFC3339Nano),
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("memory: walk archive: %w", err)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path > files[j].Path })
	return files, nil
}

const timeRFC3339Nano = "2006-01-02T15:04:05.999999999Z07:00"

func classifyArchivePath(rel string) (kind, version string) {
	switch {
	case rel == stateFile:
		return "state", ""
	case strings.HasPrefix(rel, legacyDir+"/"):
		return "snapshot", ""
	case strings.HasPrefix(rel, exportsDir+"/"):
		return "export", ""
	case strings.HasPrefix(rel, runsDir+"/"):
		return "run", ""
	case strings.HasPrefix(rel, conflictsDirV2+"/"):
		return "conflict", "v2"
	case strings.HasPrefix(rel, rollbackDirV2+"/"):
		return "rollback", "v2"
	case strings.HasPrefix(rel, importsDirV2+"/"):
		return "import", "v2"
	}
	return "other", ""
}
