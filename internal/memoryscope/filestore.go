package memoryscope

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// FileStore 把记忆、授权、使用记录分别写入本地 JSON 文件。
// 每次保存先写临时文件再 rename，保证进程崩溃时不会留下半截 JSON。
type FileStore struct {
	dir string
}

// NewFileStore 创建指向 dir 的文件存储，目录不存在时自动创建。
func NewFileStore(dir string) (*FileStore, error) {
	if dir == "" {
		return nil, errors.New("memoryscope: store directory must not be empty")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &FileStore{dir: dir}, nil
}

func (s *FileStore) path(name string) string { return filepath.Join(s.dir, name) }

func readJSON[T any](path string, empty func() T) (T, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return empty(), nil
	}
	if err != nil {
		var zero T
		return zero, err
	}
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		var zero T
		return zero, err
	}
	return out, nil
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// LoadMemories 实现 Store。
func (s *FileStore) LoadMemories(context.Context) ([]Memory, error) {
	return readJSON(s.path(memoriesFile), func() []Memory { return []Memory{} })
}

// SaveMemories 实现 Store。
func (s *FileStore) SaveMemories(_ context.Context, memories []Memory) error {
	if memories == nil {
		memories = []Memory{}
	}
	return writeJSON(s.path(memoriesFile), memories)
}

// LoadGrants 实现 Store。
func (s *FileStore) LoadGrants(context.Context) ([]Grant, error) {
	return readJSON(s.path(grantsFile), func() []Grant { return []Grant{} })
}

// SaveGrants 实现 Store。
func (s *FileStore) SaveGrants(_ context.Context, grants []Grant) error {
	if grants == nil {
		grants = []Grant{}
	}
	return writeJSON(s.path(grantsFile), grants)
}

// LoadUsage 实现 Store。
func (s *FileStore) LoadUsage(context.Context) ([]UsageRecord, error) {
	return readJSON(s.path(usageFile), func() []UsageRecord { return []UsageRecord{} })
}

// SaveUsage 实现 Store。
func (s *FileStore) SaveUsage(_ context.Context, records []UsageRecord) error {
	if records == nil {
		records = []UsageRecord{}
	}
	return writeJSON(s.path(usageFile), records)
}
