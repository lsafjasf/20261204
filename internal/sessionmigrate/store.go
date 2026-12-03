package sessionmigrate

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Store is the JSON-file backed persistence layer. All paths reported in
// records are relative to DataDir and use slash separators.
type Store struct {
	Dir   string
	Label string
}

// NewStore creates the data directory layout.
func NewStore(dataDir string) (*Store, error) {
	for _, sub := range []string{"sessions", "migrations", "legacy", "snapshots"} {
		if err := os.MkdirAll(filepath.Join(dataDir, sub), 0o755); err != nil {
			return nil, fmt.Errorf("create data dir %s: %w", sub, err)
		}
	}
	return &Store{Dir: dataDir, Label: dataDir}, nil
}

// Resolve converts a slash-separated relative path to a filesystem path.
func (s *Store) Resolve(rel string) string {
	return filepath.Join(s.Dir, filepath.FromSlash(rel))
}

// WriteBytesAtomic writes data to rel via a temp file plus rename so readers
// never observe a partially written JSON document.
func (s *Store) WriteBytesAtomic(rel string, data []byte, perm os.FileMode) error {
	target := s.Resolve(rel)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, target)
}

// WriteJSON marshals v as indented JSON and atomically writes it.
func (s *Store) WriteJSON(rel string, v any) error {
	data, err := marshalIndentJSON(v)
	if err != nil {
		return err
	}
	return s.WriteBytesAtomic(rel, data, 0o644)
}

// ReadBytes reads a relative file.
func (s *Store) ReadBytes(rel string) ([]byte, error) {
	return os.ReadFile(s.Resolve(rel))
}

// ReadJSON decodes a relative JSON file.
func (s *Store) ReadJSON(rel string, v any) error {
	data, err := s.ReadBytes(rel)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// SaveRecord persists one migration log.
func (s *Store) SaveRecord(r *Record) error {
	return s.WriteJSON("migrations/"+r.MigrationID+".json", r)
}

// LoadRecords reads all migration logs sorted by start time.
func (s *Store) LoadRecords() ([]*Record, error) {
	entries, err := os.ReadDir(s.Resolve("migrations"))
	if err != nil {
		return nil, err
	}
	var records []*Record
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		var r Record
		if err := s.ReadJSON("migrations/"+e.Name(), &r); err != nil {
			return nil, fmt.Errorf("read migration %s: %w", e.Name(), err)
		}
		records = append(records, &r)
	}
	sort.SliceStable(records, func(i, j int) bool {
		if records[i].StartedAt != records[j].StartedAt {
			return records[i].StartedAt < records[j].StartedAt
		}
		return records[i].MigrationID < records[j].MigrationID
	})
	return records, nil
}

// LoadRollbackPoints reads the rollback point index.
func (s *Store) LoadRollbackPoints() ([]RollbackPoint, error) {
	var points []RollbackPoint
	if err := s.ReadJSON("rollback-points.json", &points); err != nil {
		if os.IsNotExist(err) {
			return []RollbackPoint{}, nil
		}
		return nil, err
	}
	return points, nil
}

// SaveRollbackPoints writes the rollback point index.
func (s *Store) SaveRollbackPoints(points []RollbackPoint) error {
	return s.WriteJSON("rollback-points.json", points)
}

// SnapshotMetas scans snapshot files and computes their metadata.
func (s *Store) SnapshotMetas() ([]SnapshotMeta, error) {
	var metas []SnapshotMeta
	root := s.Resolve("snapshots")
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".snapshot.json") {
			return nil
		}
		rel, err := filepath.Rel(s.Dir, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		parts := strings.Split(filepath.ToSlash(rel), "/")
		sessionID := ""
		if len(parts) >= 2 {
			sessionID = parts[1]
		}
		migrationID := strings.TrimSuffix(d.Name(), ".snapshot.json")
		metas = append(metas, SnapshotMeta{
			RelPath:     filepath.ToSlash(rel),
			SessionID:   sessionID,
			MigrationID: migrationID,
			Bytes:       len(data),
			ModTime:     info.ModTime().Format(time.RFC3339Nano),
			SHA256:      hex.EncodeToString(sum[:]),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(metas, func(i, j int) bool { return metas[i].RelPath < metas[j].RelPath })
	return metas, nil
}

// sessionCounts is the minimal shape needed for the session list rows.
type sessionCounts struct {
	SchemaVersion string            `json:"schema_version"`
	Branches      []json.RawMessage `json:"branches"`
	Messages      []json.RawMessage `json:"messages"`
	Summaries     []json.RawMessage `json:"summaries"`
	ToolPlans     []json.RawMessage `json:"tool_plans"`
}

// SessionSummaries builds the session table rows from current session files.
func (s *Store) SessionSummaries(records []*Record) ([]SessionSummary, error) {
	entries, err := os.ReadDir(s.Resolve("sessions"))
	if err != nil {
		return nil, err
	}
	latest := map[string]*Record{}
	for _, r := range records {
		if r.MigrationID == "" {
			continue
		}
		latest[r.SessionID] = r
	}
	var summaries []SessionSummary
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		rel := "sessions/" + e.Name()
		data, err := s.ReadBytes(rel)
		if err != nil {
			return nil, err
		}
		var counts sessionCounts
		if err := json.Unmarshal(data, &counts); err != nil {
			return nil, fmt.Errorf("parse %s: %w", rel, err)
		}
		info, err := e.Info()
		if err != nil {
			return nil, err
		}
		id := strings.TrimSuffix(e.Name(), ".json")
		row := SessionSummary{
			ID: id, File: rel, SchemaVersion: counts.SchemaVersion,
			Bytes: len(data), ModTime: info.ModTime().Format(time.RFC3339Nano),
			Branches: len(counts.Branches), Messages: len(counts.Messages),
			Summaries: len(counts.Summaries), ToolPlans: len(counts.ToolPlans),
		}
		if r := latest[id]; r != nil {
			row.LastMigrationID = r.MigrationID
			row.LastStatus = r.Status
		}
		summaries = append(summaries, row)
	}
	sort.SliceStable(summaries, func(i, j int) bool { return summaries[i].ID < summaries[j].ID })
	return summaries, nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
