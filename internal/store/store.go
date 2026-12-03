// Package store 把代理切换记录（含切换原因、结构化上下文与
// 未完成动作、回执）持久化到 JSON 文件。写入采用临时文件 +
// 原子重命名，避免半写文件被读到。
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"github.com/lsafjasf/20261204/internal/model"
)

// Store 是 switch_records.json 的并发安全存储。
type Store struct {
	path    string
	mu      sync.RWMutex
	records []*model.SwitchRecord
}

// Open 打开（或创建）JSON 记录文件并载入已有记录。
func Open(path string) (*Store, error) {
	if path == "" {
		path = filepath.Join("data", "switch_records.json")
	}
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("创建数据目录 %q: %w", dir, err)
		}
	}
	s := &Store{path: path}
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.records = []*model.SwitchRecord{}
			if err := s.flushLocked(); err != nil {
				return nil, err
			}
			return s, nil
		}
		return nil, fmt.Errorf("读取记录文件 %q: %w", path, err)
	}
	if len(b) == 0 {
		s.records = []*model.SwitchRecord{}
		return s, nil
	}
	if err := json.Unmarshal(b, &s.records); err != nil {
		return nil, fmt.Errorf("解析记录文件 %q: %w", path, err)
	}
	if s.records == nil {
		s.records = []*model.SwitchRecord{}
	}
	return s, nil
}

// Path 返回 JSON 文件路径。
func (s *Store) Path() string { return s.path }

// Append 追加一条切换记录并原子落盘。
func (s *Store) Append(r *model.SwitchRecord) error {
	if r == nil {
		return errors.New("不能追加空记录")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.existsLocked(r.ID) {
		return fmt.Errorf("切换记录 ID 已存在: %s", r.ID)
	}
	s.records = append(s.records, r)
	if err := s.flushLocked(); err != nil {
		s.records = s.records[:len(s.records)-1]
		return err
	}
	return nil
}

// List 返回全部记录（按写入顺序），调用方不应修改返回的记录。
func (s *Store) List() []*model.SwitchRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*model.SwitchRecord, len(s.records))
	copy(out, s.records)
	return out
}

// ListNewest 返回按创建时间倒序的记录副本。
func (s *Store) ListNewest() []*model.SwitchRecord {
	records := s.List()
	sort.SliceStable(records, func(i, j int) bool {
		return records[i].CreatedAt.After(records[j].CreatedAt)
	})
	return records
}

// Get 按 ID 查找记录。
func (s *Store) Get(id string) (*model.SwitchRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, r := range s.records {
		if r.ID == id {
			return r, true
		}
	}
	return nil, false
}

// Count 返回记录数。
func (s *Store) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.records)
}

func (s *Store) existsLocked(id string) bool {
	for _, r := range s.records {
		if r.ID == id {
			return true
		}
	}
	return false
}

// flushLocked 把全部记录以美化 JSON 原子写入文件；调用方须持有写锁。
func (s *Store) flushLocked() error {
	b, err := json.MarshalIndent(s.records, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化切换记录: %w", err)
	}
	b = append(b, '\n')
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".switch_records-*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时文件: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return fmt.Errorf("写入临时文件: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("同步临时文件: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭临时文件: %w", err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("原子替换记录文件: %w", err)
	}
	return nil
}
