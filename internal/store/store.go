// Package store provides a JSON-file backed key/document store.
//
// Every mutation writes a new current document atomically and keeps an
// append-only history of versioned JSON files. File scoping uses os.Root
// (added in Go 1.24) so a task id can never escape the configured directory.
package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

var (
	// ErrNotFound is returned when no document exists for a key.
	ErrNotFound = errors.New("store: document not found")
	// ErrLocked is returned when an exclusive lock cannot be acquired.
	ErrLocked = errors.New("store: resource is locked")
)

const (
	currentName = "current.json"
	versionDir  = "versions"
	lockDir     = "locks"
)

// Store is a directory scoped JSON document store.
type Store struct {
	root *os.Root
	dir  string

	mu     sync.Mutex
	locked map[string]*lockEntry
}

type lockEntry struct {
	file *os.File
	ref  int
}

// Open opens (creating if needed) a store rooted at dir.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("store: create root: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("store: open root: %w", err)
	}
	return &Store{root: root, dir: dir, locked: make(map[string]*lockEntry)}, nil
}

// Dir returns the on-disk root directory.
func (s *Store) Dir() string { return s.dir }

// Close releases the scoped root handle.
func (s *Store) Close() error { return s.root.Close() }

// Unlock releases an exclusive key lock previously taken with Lock.
func (s *Store) Unlock(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.locked[key]
	if !ok {
		return
	}
	entry.ref--
	if entry.ref > 0 {
		return
	}
	_ = syscall.Flock(int(entry.file.Fd()), syscall.LOCK_UN)
	_ = entry.file.Close()
	delete(s.locked, key)
}

// Lock acquires an exclusive, reentrant lock for key.
//
// The underlying lock is an flock on a per-key file, so it is honored across
// processes as well as goroutines. The returned release function must be
// called (typically deferred) once the critical section ends.
func (s *Store) Lock(key string) (release func(), err error) {
	s.mu.Lock()
	if entry, ok := s.locked[key]; ok {
		entry.ref++
		s.mu.Unlock()
		return func() { s.Unlock(key) }, nil
	}
	s.mu.Unlock()

	if err := s.mkdirAll(lockDir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(lockDir, sanitize(key)+".lock")
	file, err := s.root.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("store: open lock %q: %w", key, err)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrLocked
		}
		return nil, fmt.Errorf("store: flock %q: %w", key, err)
	}

	s.mu.Lock()
	if entry, ok := s.locked[key]; ok { // raced with another goroutine
		entry.ref++
		s.mu.Unlock()
		_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		_ = file.Close()
		return func() { s.Unlock(key) }, nil
	}
	s.locked[key] = &lockEntry{file: file, ref: 1}
	s.mu.Unlock()
	return func() { s.Unlock(key) }, nil
}

func sanitize(key string) string {
	var b strings.Builder
	for _, r := range key {
		switch {
		case r == '/':
			b.WriteByte('/')
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z',
			r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "_"
	}
	return b.String()
}

func versionName(v int64) string {
	return "v" + strconv.FormatInt(v, 10) + ".json"
}

// Versions returns the stored revision numbers for key in ascending order.
func (s *Store) Versions(key string) ([]int64, error) {
	dir := filepath.Join(sanitize(key), versionDir)
	entries, err := fs.ReadDir(s.root.FS(), dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	out := make([]int64, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "v") || !strings.HasSuffix(name, ".json") {
			continue
		}
		n, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(name, "v"), ".json"), 10, 64)
		if err != nil {
			continue
		}
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out, nil
}
