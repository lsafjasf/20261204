package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// CapacityEntry 表示一条容量记录。Locked 为 true 的记录来自人工承诺，
// 预测重算只允许覆盖未锁定（Locked=false）的记录。
type CapacityEntry struct {
	ID        string    `json:"id"`
	Model     string    `json:"model"`
	Capacity  int       `json:"capacity"` // 并发数
	Source    string    `json:"source"`   // forecast | manual
	Locked    bool      `json:"locked"`
	Note      string    `json:"note,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// ApprovedPlan 记录一次已获批并生效的方案。
type ApprovedPlan struct {
	PlanID      string    `json:"planId"`
	Kind        string    `json:"kind"` // reserve | queue | batch
	Model       string    `json:"model"`
	QuotaBefore int       `json:"quotaBefore"`
	QuotaAfter  int       `json:"quotaAfter"`
	Cost        float64   `json:"cost"`
	ApprovedAt  time.Time `json:"approvedAt"`
}

// State 是持久化到 JSON 文件的完整状态。
type State struct {
	Quota         int             `json:"quota"` // 当前生效配额（仅审批通过后改变）
	Unlocked      []CapacityEntry `json:"unlocked"`
	Commitments   []CapacityEntry `json:"commitments"` // 旧人工承诺，永不被重算覆盖
	ApprovedPlans []ApprovedPlan  `json:"approvedPlans"`
}

// Store 提供带锁的 JSON 文件持久化。
type Store struct {
	mu   sync.Mutex
	path string
	st   State
}

func OpenStore(path string) (*Store, error) {
	s := &Store{path: path, st: State{Quota: 100}}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, s.saveLocked()
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &s.st); err != nil {
		return nil, fmt.Errorf("解析状态文件失败: %w", err)
	}
	return s, nil
}

func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.st, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Snapshot 返回当前状态副本，供规划页回读。
func (s *Store) Snapshot() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st
}

// ApplyForecast 用最新预测结果替换全部未锁定容量，人工承诺保持不变。
func (s *Store) ApplyForecast(entries []CapacityEntry) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range entries {
		entries[i].Locked = false
		entries[i].Source = "forecast"
	}
	s.st.Unlocked = entries
	return s.st, s.saveLocked()
}

// AddCommitment 追加一条人工承诺（锁定，预测重算不得覆盖）。
func (s *Store) AddCommitment(e CapacityEntry) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e.Locked = true
	e.Source = "manual"
	e.UpdatedAt = time.Now()
	if e.ID == "" {
		e.ID = fmt.Sprintf("cmt-%d", time.Now().UnixNano())
	}
	s.st.Commitments = append(s.st.Commitments, e)
	return s.st, s.saveLocked()
}

// ApprovePlan 仅在方案获批时调用，负责改变配额并留痕。
func (s *Store) ApprovePlan(p ApprovedPlan) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p.ApprovedAt = time.Now()
	p.QuotaBefore = s.st.Quota
	s.st.Quota = p.QuotaAfter
	s.st.ApprovedPlans = append(s.st.ApprovedPlans, p)
	return s.st, s.saveLocked()
}
