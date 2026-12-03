package docgroup

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// SourceRecord describes one retrieval hit and the index it came from. It is
// persisted even after duplicate hits merge, so every index source stays
// visible on the result page.
type SourceRecord struct {
	MemberKey   string `json:"memberKey"`
	DocID       string `json:"docId"`
	IndexSource string `json:"indexSource"`
	Lang        string `json:"lang"`
	Version     string `json:"version"`
	Title       string `json:"title"`
	Location    string `json:"location,omitempty"`
}

// SourcesFile is the on-disk JSON layout for index source records.
type SourcesFile struct {
	UpdatedAt string         `json:"updatedAt"`
	Sources   []SourceRecord `json:"sources"`
}

// SplitRecord stores how an erroneously merged group was divided. OriginalGroup
// keeps the pre-split group ID so the merge can be restored later.
type SplitRecord struct {
	SplitID       string   `json:"splitId"`
	OriginalGroup string   `json:"originalGroup"`
	ResultGroups  []string `json:"resultGroups"`
	// Partitions holds the member-key partition for each result group, in the
	// same order as ResultGroups, so the split can be replayed deterministically.
	Partitions [][]string `json:"partitions"`
	MemberKeys []string   `json:"memberKeys"`
	Reason     string     `json:"reason,omitempty"`
	CreatedAt  string     `json:"createdAt"`
	RestoredAt string     `json:"restoredAt,omitempty"`
}

// SplitsFile is the on-disk JSON layout for split relationships.
type SplitsFile struct {
	UpdatedAt string        `json:"updatedAt"`
	Splits    []SplitRecord `json:"splits"`
}

// Store persists index sources and split relationships as JSON files.
type Store struct {
	sourcesPath string
	splitsPath  string
}

// NewStore creates a Store backed by the two JSON files in dir.
func NewStore(dir string) *Store {
	return &Store{
		sourcesPath: filepath.Join(dir, "index_sources.json"),
		splitsPath:  filepath.Join(dir, "split_relations.json"),
	}
}

// SourcesPath and SplitsPath expose the JSON file locations.
func (s *Store) SourcesPath() string { return s.sourcesPath }
func (s *Store) SplitsPath() string  { return s.splitsPath }

// SaveSources overwrites the index source JSON file atomically.
func (s *Store) SaveSources(records []SourceRecord) error {
	sort.Slice(records, func(i, j int) bool { return records[i].MemberKey < records[j].MemberKey })
	payload := SourcesFile{UpdatedAt: time.Now().UTC().Format(time.RFC3339), Sources: records}
	return writeJSONAtomic(s.sourcesPath, payload)
}

// LoadSources reads the index source JSON file; an absent file yields no rows.
func (s *Store) LoadSources() (SourcesFile, error) {
	var out SourcesFile
	raw, err := os.ReadFile(s.sourcesPath)
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(raw, &out)
	return out, err
}

// SaveSplits overwrites the split relationship JSON file atomically.
func (s *Store) SaveSplits(records []SplitRecord) error {
	sort.Slice(records, func(i, j int) bool {
		if records[i].OriginalGroup != records[j].OriginalGroup {
			return records[i].OriginalGroup < records[j].OriginalGroup
		}
		return records[i].CreatedAt < records[j].CreatedAt
	})
	payload := SplitsFile{UpdatedAt: time.Now().UTC().Format(time.RFC3339), Splits: records}
	return writeJSONAtomic(s.splitsPath, payload)
}

// LoadSplits reads the split relationship JSON file; an absent file yields no rows.
func (s *Store) LoadSplits() (SplitsFile, error) {
	var out SplitsFile
	raw, err := os.ReadFile(s.splitsPath)
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(raw, &out)
	return out, err
}

func writeJSONAtomic(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal %s: %w", path, err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return fmt.Errorf("temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	_ = tmp.Chmod(0o644)
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		tmp.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}
