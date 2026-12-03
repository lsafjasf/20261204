// Package plan 用 JSON 文件持久化旧执行计划与迁移建议。
package plan

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Plan 是一次历史执行计划，记录当时使用的工具版本与参数。
type Plan struct {
	ID          string         `json:"id"`
	Tool        string         `json:"tool"`
	ToolVersion string         `json:"toolVersion"`
	Params      map[string]any `json:"params"`
	CreatedAt   time.Time      `json:"createdAt"`
}

// Migration 是针对旧计划生成的迁移建议。
type Migration struct {
	PlanID      string    `json:"planId"`
	Tool        string    `json:"tool"`
	FromVersion string    `json:"fromVersion"`
	ToVersion   string    `json:"toVersion"`
	Note        string    `json:"note"`
	CreatedAt   time.Time `json:"createdAt"`
}

// Store 以两个 JSON 文件分别保存计划与迁移建议。
type Store struct {
	mu            sync.Mutex
	plansPath     string
	migrationPath string
}

func NewStore(dir string) *Store {
	return &Store{
		plansPath:     filepath.Join(dir, "plans.json"),
		migrationPath: filepath.Join(dir, "migrations.json"),
	}
}

func (s *Store) SavePlan(p Plan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	plans, err := readJSON[[]Plan](s.plansPath)
	if err != nil {
		return err
	}
	plans = append(plans, p)
	return writeJSON(s.plansPath, plans)
}

func (s *Store) Plans() ([]Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return readJSON[[]Plan](s.plansPath)
}

func (s *Store) SaveMigration(m Migration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ms, err := readJSON[[]Migration](s.migrationPath)
	if err != nil {
		return err
	}
	for _, existing := range ms {
		if existing.PlanID == m.PlanID && existing.ToVersion == m.ToVersion {
			return nil // 同一计划的同一目标版本只建议一次
		}
	}
	ms = append(ms, m)
	return writeJSON(s.migrationPath, ms)
}

func (s *Store) Migrations() ([]Migration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return readJSON[[]Migration](s.migrationPath)
}

func readJSON[T any](path string) (T, error) {
	var zero T
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return zero, nil
	}
	if err != nil {
		return zero, fmt.Errorf("读取 %s 失败: %w", path, err)
	}
	if err := json.Unmarshal(data, &zero); err != nil {
		return zero, fmt.Errorf("解析 %s 失败: %w", path, err)
	}
	return zero, nil
}

func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("写入 %s 失败: %w", tmp, err)
	}
	return os.Rename(tmp, path)
}
