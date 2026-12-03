package saga

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// Store persists compensation plans as JSON files on local disk.
type Store struct {
	mu  sync.Mutex
	dir string
}

func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create plan dir: %w", err)
	}
	return &Store{dir: dir}, nil
}

func (s *Store) path(id string) string {
	return filepath.Join(s.dir, id+".json")
}

// Save writes (or atomically replaces) a plan JSON file.
func (s *Store) Save(plan *Plan) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal plan: %w", err)
	}
	tmp := s.path(plan.ID) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write plan: %w", err)
	}
	if err := os.Rename(tmp, s.path(plan.ID)); err != nil {
		return fmt.Errorf("commit plan: %w", err)
	}
	return nil
}

func (s *Store) Get(id string) (*Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := os.ReadFile(s.path(id))
	if err != nil {
		return nil, fmt.Errorf("read plan %s: %w", id, err)
	}
	var plan Plan
	if err := json.Unmarshal(data, &plan); err != nil {
		return nil, fmt.Errorf("decode plan %s: %w", id, err)
	}
	return &plan, nil
}

// List returns all plans, newest first.
func (s *Store) List() ([]*Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("list plans: %w", err)
	}
	var plans []*Plan
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.dir, e.Name()))
		if err != nil {
			continue
		}
		var plan Plan
		if json.Unmarshal(data, &plan) == nil {
			plans = append(plans, &plan)
		}
	}
	sort.Slice(plans, func(i, j int) bool {
		return plans[i].CreatedAt.After(plans[j].CreatedAt)
	})
	return plans, nil
}

// UpdateManualItem changes the human-handling status of an irreversible step
// and persists the change, keeping the plan JSON the single source of truth.
func (s *Store) UpdateManualItem(planID, stepID, status, note string) (*Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := os.ReadFile(s.path(planID))
	if err != nil {
		return nil, fmt.Errorf("read plan: %w", err)
	}
	var plan Plan
	if err := json.Unmarshal(data, &plan); err != nil {
		return nil, fmt.Errorf("decode plan: %w", err)
	}

	now := time.Now().UTC()
	found := false
	for i := range plan.ManualItems {
		if plan.ManualItems[i].StepID == stepID {
			plan.ManualItems[i].Status = status
			plan.ManualItems[i].ResolvedNote = note
			plan.ManualItems[i].UpdatedAt = &now
			found = true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("manual item %s not found in plan %s", stepID, planID)
	}

	out, err := json.MarshalIndent(&plan, "", "  ")
	if err != nil {
		return nil, err
	}
	tmp := s.path(planID) + ".tmp"
	if err := os.WriteFile(tmp, out, 0o644); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, s.path(planID)); err != nil {
		return nil, err
	}
	return &plan, nil
}
