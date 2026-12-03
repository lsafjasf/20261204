package state

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	OverlimitFilename = "overlimit.json"
	CacheFilename     = "tokenizer-cache.json"

	defaultMaxCacheEntries = 4000
	defaultMaxFragments    = 2000
)

// Store owns both JSON documents and serializes access to them.
type Store struct {
	mu sync.Mutex

	dir             string
	overlimit       OverlimitDocument
	cache           CacheDocument
	hits            int64
	misses          int64
	invalidations   int64
	maxCacheEntries int
	maxFragments    int
}

// Open loads state from dir, creating the directory and both JSON files when
// they do not exist. A schema mismatch is reported rather than silently
// discarding persisted fragments.
func Open(dir string) (*Store, error) {
	if dir == "" {
		return nil, fmt.Errorf("state: directory is required")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("state: create directory: %w", err)
	}
	s := &Store{
		dir:             dir,
		maxCacheEntries: defaultMaxCacheEntries,
		maxFragments:    defaultMaxFragments,
	}

	foundOverlimit, err := loadJSON(s.overlimitPath(), &s.overlimit)
	if err != nil {
		return nil, err
	}
	if !foundOverlimit {
		s.overlimit = OverlimitDocument{
			SchemaVersion: schemaVersion, UpdatedAt: time.Now().UTC(), Fragments: []Fragment{},
		}
		if err := writeJSON(s.overlimitPath(), s.overlimit); err != nil {
			return nil, err
		}
	} else if s.overlimit.SchemaVersion != schemaVersion {
		return nil, fmt.Errorf("state: unsupported overlimit schema %d", s.overlimit.SchemaVersion)
	}
	if s.overlimit.Fragments == nil {
		s.overlimit.Fragments = []Fragment{}
	}

	foundCache, err := loadJSON(s.cachePath(), &s.cache)
	if err != nil {
		return nil, err
	}
	if !foundCache {
		s.cache = CacheDocument{
			SchemaVersion:     schemaVersion,
			UpdatedAt:         time.Now().UTC(),
			TokenizerVersions: map[string]string{},
			Entries:           map[string]CacheEntry{},
		}
		if err := writeJSON(s.cachePath(), s.cache); err != nil {
			return nil, err
		}
	} else if s.cache.SchemaVersion != schemaVersion {
		return nil, fmt.Errorf("state: unsupported tokenizer cache schema %d", s.cache.SchemaVersion)
	}
	if s.cache.TokenizerVersions == nil {
		s.cache.TokenizerVersions = map[string]string{}
	}
	if s.cache.Entries == nil {
		s.cache.Entries = map[string]CacheEntry{}
	}
	return s, nil
}

// OverlimitPath returns the fragment JSON path.
func (s *Store) OverlimitPath() string { return s.overlimitPath() }

// CachePath returns the tokenizer cache JSON path.
func (s *Store) CachePath() string { return s.cachePath() }

func (s *Store) overlimitPath() string { return filepath.Join(s.dir, OverlimitFilename) }
func (s *Store) cachePath() string     { return filepath.Join(s.dir, CacheFilename) }

// Stats returns a consistent activity snapshot.
func (s *Store) Stats() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Stats{
		CacheHits:          s.hits,
		CacheMisses:        s.misses,
		CacheInvalidations: s.invalidations,
		Fragments:          len(s.overlimit.Fragments),
	}
}

func loadJSON(path string, dst any) (bool, error) {
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("state: open %s: %w", path, err)
	}
	defer file.Close()

	decoder := json.NewDecoder(file)
	if err := decoder.Decode(dst); err != nil {
		return false, fmt.Errorf("state: decode %s: %w", path, err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return false, fmt.Errorf("state: trailing data in %s", path)
	}
	return true, nil
}

func writeJSON(path string, doc any) error {
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("state: marshal %s: %w", path, err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("state: create temp for %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("state: chmod temp for %s: %w", path, err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("state: write temp for %s: %w", path, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("state: sync temp for %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("state: close temp for %s: %w", path, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("state: replace %s: %w", path, err)
	}
	return nil
}

// WriteJSON atomically writes one JSON document with owner-only permissions.
// It is used for generated fixtures as well as service state.
func WriteJSON(path string, doc any) error { return writeJSON(path, doc) }

func (s *Store) touch() time.Time { return time.Now().UTC() }
