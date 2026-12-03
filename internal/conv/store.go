package conv

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Artifact file names persisted under the output directory.
const (
	FileCompressionDiffs = "compression_diffs.json"
	FileLockedMessages   = "locked_messages.json"
	FileSummaryVersions  = "summary_versions.json"
	FileDiffPage         = "diff.html"
)

// Store persists the required JSON artifacts with atomic writes.
type Store struct {
	Dir string
}

// NewStore creates a Store rooted at dir.
func NewStore(dir string) *Store {
	return &Store{Dir: dir}
}

// EnsureDir creates the output directory if missing.
func (s *Store) EnsureDir() error {
	return os.MkdirAll(s.Dir, 0o755)
}

// Path returns the absolute-ish path of a file in the store directory.
func (s *Store) Path(name string) string {
	return filepath.Join(s.Dir, name)
}

// WriteJSON atomically marshals v as indented JSON and renames a temp file
// into place, so readers never observe a partially written artifact.
func (s *Store) WriteJSON(name string, v any) error {
	if err := s.EnsureDir(); err != nil {
		return fmt.Errorf("create output dir: %w", err)
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal %s: %w", name, err)
	}
	raw = append(raw, '\n')

	tmp, err := os.CreateTemp(s.Dir, "."+name+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp for %s: %w", name, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("write temp %s: %w", name, err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return fmt.Errorf("chmod temp %s: %w", name, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync temp %s: %w", name, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp %s: %w", name, err)
	}
	if err := os.Rename(tmpName, s.Path(name)); err != nil {
		return fmt.Errorf("rename %s: %w", name, err)
	}
	return nil
}

// ReadJSON loads a JSON artifact. A missing file yields the zero value and
// false instead of an error, so callers can bootstrap state.
func (s *Store) ReadJSON(name string, dst any) (bool, error) {
	raw, err := os.ReadFile(s.Path(name))
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("read %s: %w", name, err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return false, fmt.Errorf("parse %s: %w", name, err)
	}
	return true, nil
}

// WriteHTML writes the generated diff page.
func (s *Store) WriteHTML(name string, content []byte) error {
	if err := s.EnsureDir(); err != nil {
		return err
	}
	return os.WriteFile(s.Path(name), content, 0o644)
}

// SaveCompressionDiffs persists the full compression-diff file.
func (s *Store) SaveCompressionDiffs(f CompressionDiffFile) error {
	return s.WriteJSON(FileCompressionDiffs, f)
}

// LoadCompressionDiffs reads the compression-diff file.
func (s *Store) LoadCompressionDiffs() (CompressionDiffFile, bool, error) {
	var f CompressionDiffFile
	ok, err := s.ReadJSON(FileCompressionDiffs, &f)
	return f, ok, err
}

// SaveLockedMessages persists the locked-messages file.
func (s *Store) SaveLockedMessages(f LockedMessagesFile) error {
	return s.WriteJSON(FileLockedMessages, f)
}

// LoadLockedMessages reads the locked-messages file.
func (s *Store) LoadLockedMessages() (LockedMessagesFile, bool, error) {
	var f LockedMessagesFile
	ok, err := s.ReadJSON(FileLockedMessages, &f)
	return f, ok, err
}

// SaveSummaryVersions persists the summary-versions file.
func (s *Store) SaveSummaryVersions(f SummaryVersionsFile) error {
	return s.WriteJSON(FileSummaryVersions, f)
}

// LoadSummaryVersions reads the summary-versions file.
func (s *Store) LoadSummaryVersions() (SummaryVersionsFile, bool, error) {
	var f SummaryVersionsFile
	ok, err := s.ReadJSON(FileSummaryVersions, &f)
	return f, ok, err
}
