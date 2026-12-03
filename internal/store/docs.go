package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func (s *Store) mkdirAll(rel string, perm fs.FileMode) error {
	if rel == "" || rel == "." {
		return nil
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	cur := ""
	for _, part := range parts {
		if part == "" {
			continue
		}
		if cur == "" {
			cur = part
		} else {
			cur = filepath.Join(cur, part)
		}
		if err := s.root.Mkdir(cur, perm); err != nil && !errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("store: mkdir %q: %w", cur, err)
		}
	}
	return nil
}

// ListDir returns the entry names of a directory under the store root.
// A missing directory yields a nil slice and no error.
func (s *Store) ListDir(rel string) ([]string, error) {
	entries, err := fs.ReadDir(s.root.FS(), rel)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// Exists reports whether a current document for key exists.
func (s *Store) Exists(key string) (bool, error) {
	_, err := s.root.Stat(filepath.Join(sanitize(key), currentName))
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, err
}

// ReadJSON unmarshals the current document for key into dst.
func (s *Store) ReadJSON(key string, dst any) error {
	file, err := s.root.Open(filepath.Join(sanitize(key), currentName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrNotFound
		}
		return fmt.Errorf("store: read %q: %w", key, err)
	}
	defer file.Close()
	dec := json.NewDecoder(file)
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("store: decode %q: %w", key, err)
	}
	return nil
}

// ReadVersionJSON unmarshals a specific historical revision for key.
func (s *Store) ReadVersionJSON(key string, version int64, dst any) error {
	file, err := s.root.Open(filepath.Join(sanitize(key), versionDir, versionName(version)))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrNotFound
		}
		return fmt.Errorf("store: read version %q v%d: %w", key, version, err)
	}
	defer file.Close()
	if err := json.NewDecoder(file).Decode(dst); err != nil {
		return fmt.Errorf("store: decode version %q v%d: %w", key, version, err)
	}
	return nil
}

// revisionMeta is a sidecar tracking the store-owned revision counter. It is
// deliberately independent of any "version" field inside business documents.
type revisionMeta struct {
	Revision int64 `json:"revision"`
}

func metaPath(base string) string { return filepath.Join(base, ".revision.json") }

// currentRevision returns the revision of the stored current document, or 0
// when nothing has been written yet.
func (s *Store) currentRevision(base string) (int64, error) {
	var meta revisionMeta
	switch err := s.readJSONPath(metaPath(base), &meta); {
	case err == nil:
		return meta.Revision, nil
	case errors.Is(err, ErrNotFound):
		return 0, nil
	default:
		return 0, err
	}
}

func (s *Store) readJSONPath(rel string, dst any) error {
	file, err := s.root.Open(rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrNotFound
		}
		return fmt.Errorf("store: open %q: %w", rel, err)
	}
	defer file.Close()
	if err := json.NewDecoder(file).Decode(dst); err != nil {
		return fmt.Errorf("store: decode %q: %w", rel, err)
	}
	return nil
}

// WriteJSON atomically stores value as the current document and retains the
// previous revision under the versions directory. The returned number is the
// store-owned, monotonically increasing revision of the new document.
func (s *Store) WriteJSON(key string, value any) (int64, error) {
	base := sanitize(key)
	if err := s.mkdirAll(filepath.Join(base, versionDir), 0o755); err != nil {
		return 0, err
	}

	revision, err := s.currentRevision(base)
	if err != nil {
		return 0, err
	}
	exists, err := s.Exists(key)
	if err != nil {
		return 0, err
	}
	if exists {
		prev, err := s.readCurrentBytes(base)
		if err != nil {
			return 0, err
		}
		if err := s.writeFile(filepath.Join(base, versionDir, versionName(revision)), prev); err != nil {
			return 0, err
		}
	}

	payload, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return 0, fmt.Errorf("store: marshal %q: %w", key, err)
	}
	if err := s.writeFile(filepath.Join(base, currentName), append(payload, '\n')); err != nil {
		return 0, err
	}

	next := revision + 1
	metaBytes, err := json.MarshalIndent(revisionMeta{Revision: next}, "", "  ")
	if err != nil {
		return 0, err
	}
	if err := s.writeFile(metaPath(base), append(metaBytes, '\n')); err != nil {
		return 0, err
	}
	return next, nil
}

// AppendJSON appends value as an immutable entry of an append-only history.
func (s *Store) AppendJSON(historyKey string, value any) error {
	base := filepath.Join(sanitize(historyKey), "history")
	if err := s.mkdirAll(base, 0o755); err != nil {
		return err
	}
	entries, err := fs.ReadDir(s.root.FS(), base)
	if err != nil {
		return fmt.Errorf("store: list history %q: %w", historyKey, err)
	}
	seq := int64(0)
	for _, e := range entries {
		var n int64
		if _, err := fmt.Sscanf(e.Name(), "%06d.json", &n); err == nil && n >= seq {
			seq = n + 1
		}
	}
	payload, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("store: marshal history %q: %w", historyKey, err)
	}
	payload = append(payload, '\n')
	return s.writeFile(filepath.Join(base, fmt.Sprintf("%06d.json", seq)), payload)
}

// ReadHistoryJSON reads all entries of an append-only history into dstSlice,
// which must be a pointer to a slice.
func (s *Store) ReadHistoryJSON(historyKey string, dstSlice any) error {
	base := filepath.Join(sanitize(historyKey), "history")
	entries, err := fs.ReadDir(s.root.FS(), base)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return json.Unmarshal([]byte("[]"), dstSlice)
		}
		return err
	}
	var raw bytes.Buffer
	raw.WriteByte('[')
	first := true
	for _, e := range entries {
		data, err := fs.ReadFile(s.root.FS(), filepath.ToSlash(filepath.Join(base, e.Name())))
		if err != nil {
			return err
		}
		if !first {
			raw.WriteByte(',')
		}
		raw.Write(bytes.TrimSpace(data))
		first = false
	}
	raw.WriteByte(']')
	if err := json.Unmarshal(raw.Bytes(), dstSlice); err != nil {
		return fmt.Errorf("store: decode history %q: %w", historyKey, err)
	}
	return nil
}

func (s *Store) readCurrentBytes(base string) ([]byte, error) {
	data, err := fs.ReadFile(s.root.FS(), filepath.ToSlash(filepath.Join(base, currentName)))
	if err != nil {
		return nil, fmt.Errorf("store: read current: %w", err)
	}
	return data, nil
}

func (s *Store) writeFile(rel string, data []byte) error {
	tmp := rel + ".tmp"
	file, err := s.root.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("store: create %q: %w", rel, err)
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return fmt.Errorf("store: write %q: %w", rel, err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return fmt.Errorf("store: sync %q: %w", rel, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("store: close %q: %w", rel, err)
	}
	if err := os.Rename(filepath.Join(s.dir, tmp), filepath.Join(s.dir, rel)); err != nil {
		return fmt.Errorf("store: rename %q: %w", rel, err)
	}
	return nil
}
