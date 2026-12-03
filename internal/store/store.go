package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"escsearch/internal/strategy"
)

// FileStore 把每个会话以 <id>.json 的形式落盘，
// 写入采用临时文件 + rename 的原子替换，避免半截 JSON。
type FileStore struct {
	mu  sync.Mutex
	dir string
}

// NewFileStore 创建存储目录（若不存在）。
func NewFileStore(dir string) (*FileStore, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("创建存储目录失败: %w", err)
	}
	return &FileStore{dir: dir}, nil
}

// Save 原子写入一个会话快照。
func (s *FileStore) Save(session strategy.Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := json.MarshalIndent(session, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化会话失败: %w", err)
	}
	final := s.path(session.ID)
	tmp := final + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("写入临时文件失败: %w", err)
	}
	if err := os.Rename(tmp, final); err != nil {
		return fmt.Errorf("替换会话文件失败: %w", err)
	}
	return nil
}

// Load 读取一个会话。
func (s *FileStore) Load(id string) (strategy.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.path(id))
	if err != nil {
		return strategy.Session{}, err
	}
	var session strategy.Session
	if err := json.Unmarshal(data, &session); err != nil {
		return strategy.Session{}, fmt.Errorf("解析会话文件失败: %w", err)
	}
	return session, nil
}

// List 按更新时间倒序返回全部会话摘要。
func (s *FileStore) List() ([]strategy.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	sessions := make([]strategy.Session, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.dir, entry.Name()))
		if err != nil {
			continue
		}
		var session strategy.Session
		if err := json.Unmarshal(data, &session); err != nil {
			continue
		}
		sessions = append(sessions, session)
	}
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].UpdatedAt.After(sessions[j].UpdatedAt)
	})
	return sessions, nil
}

// ErrNotFound 表示会话文件不存在。
var ErrNotFound = errors.New("会话不存在")

func (s *FileStore) path(id string) string {
	return filepath.Join(s.dir, id+".json")
}
