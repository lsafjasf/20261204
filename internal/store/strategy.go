package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"qcrouter/internal/domain"
)

var ErrNotFound = errors.New("not found")

// StrategyStore 把策略页维护的策略持久化到单个 JSON 文件。
type StrategyStore struct {
	mu    sync.RWMutex
	path  string
	items map[string]domain.Strategy
}

func NewStrategyStore(dataDir string) (*StrategyStore, error) {
	s := &StrategyStore{
		path:  filepath.Join(dataDir, "strategies.json"),
		items: map[string]domain.Strategy{},
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	if err := readJSON(s.path, &s.items); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return s, nil
}

func (s *StrategyStore) persistLocked() error {
	return writeJSONAtomic(s.path, s.items)
}

func (s *StrategyStore) List() []domain.Strategy {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.Strategy, 0, len(s.items))
	for _, item := range s.items {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

func (s *StrategyStore) Get(id string) (domain.Strategy, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.items[id]
	if !ok {
		return domain.Strategy{}, fmt.Errorf("%w: strategy %s", ErrNotFound, id)
	}
	return item, nil
}

// Active 返回当前唯一的生产策略（影子/归档策略不影响生产流量）。
func (s *StrategyStore) Active() (domain.Strategy, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, item := range s.items {
		if item.Status == domain.StatusActive {
			return item, true
		}
	}
	return domain.Strategy{}, false
}

// Create 新建策略一律以 shadow 状态进入，不能直接成为生产策略。
func (s *StrategyStore) Create(name, note string, kind domain.StrategyKind, t domain.Thresholds) (domain.Strategy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	id := fmt.Sprintf("strat-%d", now.UnixNano())
	strategy := domain.Strategy{
		ID: id, Name: name, Kind: kind, Status: domain.StatusShadow,
		Thresholds: t, CreatedAt: now, UpdatedAt: now, Revision: 1, Note: note,
	}
	s.items[id] = strategy
	return strategy, s.persistLocked()
}

// UpdateThresholds 仅允许修改影子策略；生产策略必须先复制为影子版本。
func (s *StrategyStore) UpdateThresholds(id string, t domain.Thresholds, note string) (domain.Strategy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.items[id]
	if !ok {
		return domain.Strategy{}, fmt.Errorf("%w: strategy %s", ErrNotFound, id)
	}
	if item.Status != domain.StatusShadow {
		return domain.Strategy{}, fmt.Errorf("strategy %s 处于 %s 状态，阈值只能在影子状态调整", id, item.Status)
	}
	item.Thresholds = t
	item.Revision++
	item.UpdatedAt = time.Now().UTC()
	if note != "" {
		item.Note = note
	}
	s.items[id] = item
	return item, s.persistLocked()
}

// Promote 把影子策略晋升为生产策略，旧生产策略转为归档。
func (s *StrategyStore) Promote(id string) (domain.Strategy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	candidate, ok := s.items[id]
	if !ok {
		return domain.Strategy{}, fmt.Errorf("%w: strategy %s", ErrNotFound, id)
	}
	if candidate.Status != domain.StatusShadow {
		return domain.Strategy{}, fmt.Errorf("只有影子策略可以晋升，当前状态 %s", candidate.Status)
	}
	now := time.Now().UTC()
	for key, item := range s.items {
		if item.Status == domain.StatusActive {
			item.Status = domain.StatusArchived
			item.UpdatedAt = now
			s.items[key] = item
		}
	}
	candidate.Status = domain.StatusActive
	candidate.Revision++
	candidate.UpdatedAt = now
	s.items[id] = candidate
	return candidate, s.persistLocked()
}

func (s *StrategyStore) Archive(id string) (domain.Strategy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.items[id]
	if !ok {
		return domain.Strategy{}, fmt.Errorf("%w: strategy %s", ErrNotFound, id)
	}
	if item.Status == domain.StatusActive {
		return domain.Strategy{}, errors.New("生产策略不能直接归档，请先晋升其他策略")
	}
	item.Status = domain.StatusArchived
	item.UpdatedAt = time.Now().UTC()
	s.items[id] = item
	return item, s.persistLocked()
}
