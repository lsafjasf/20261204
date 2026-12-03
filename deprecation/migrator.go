package main

import (
	"errors"
	"fmt"
	"time"
)

// Migrator builds migration plans, simulates them against the local
// mock client, and gates deprecation on unmigrated dependencies.
type Migrator struct {
	store *Store
	mock  *MockClient
}

func NewMigrator(s *Store, m *MockClient) *Migrator {
	return &Migrator{store: s, mock: m}
}

// GeneratePlan scans stored dependencies of fromID, simulates each
// against toID with mock responses, and records the plan.
func (mg *Migrator) GeneratePlan(fromID, toID string) (*MigrationPlan, error) {
	plan := &MigrationPlan{
		ID:          fmt.Sprintf("plan-%d", time.Now().UnixNano()),
		FromVersion: fromID,
		ToVersion:   toID,
		CreatedAt:   time.Now(),
	}
	var to *VersionConfig
	mg.store.View(func(d *storeData) {
		for i := range d.Versions {
			if d.Versions[i].ID == toID {
				to = &d.Versions[i]
			}
		}
		for _, dep := range d.Dependencies {
			if dep.VersionID != fromID {
				continue
			}
			item := PlanItem{
				DependencyID: dep.ID,
				Type:         dep.Type,
				Name:         dep.Name,
			}
			if to != nil {
				item.Compatible, item.MockResponse = mg.mock.CheckCompatibility(dep, *to)
			}
			switch {
			case item.Compatible:
				item.Action = "auto-migrate"
			case dep.Type == "caller" || dep.Type == "prompt":
				item.Action = "manual-review"
			default:
				item.Action = "incompatible"
			}
			plan.Items = append(plan.Items, item)
		}
	})
	if to == nil {
		return nil, fmt.Errorf("target version %q not registered", toID)
	}
	plan.Simulated = true
	plan.Passed = true
	for _, it := range plan.Items {
		if it.Action == "incompatible" {
			plan.Passed = false
			break
		}
	}
	err := mg.store.Update(func(d *storeData) error {
		d.Plans = append(d.Plans, *plan)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return plan, nil
}

// MarkMigrated flags a dependency as migrated.
func (mg *Migrator) MarkMigrated(depID string) error {
	return mg.store.Update(func(d *storeData) error {
		for i := range d.Dependencies {
			if d.Dependencies[i].ID == depID {
				d.Dependencies[i].Migrated = true
				return nil
			}
		}
		return fmt.Errorf("dependency %q not found", depID)
	})
}

// Deprecate blocks the shutdown while unmigrated dependencies remain.
func (mg *Migrator) Deprecate(versionID string) error {
	var blockers []string
	err := mg.store.Update(func(d *storeData) error {
		idx := -1
		for i := range d.Versions {
			if d.Versions[i].ID == versionID {
				idx = i
			}
		}
		if idx < 0 {
			return fmt.Errorf("version %q not registered", versionID)
		}
		for _, dep := range d.Dependencies {
			if dep.VersionID == versionID && !dep.Migrated {
				blockers = append(blockers, fmt.Sprintf("%s/%s", dep.Type, dep.Name))
			}
		}
		if len(blockers) > 0 {
			return errBlocked
		}
		d.Versions[idx].Status = "deprecated"
		return nil
	})
	if errors.Is(err, errBlocked) {
		return fmt.Errorf("deprecation blocked: %d unmigrated dependencies: %v", len(blockers), blockers)
	}
	return err
}

var errBlocked = errors.New("blocked")
