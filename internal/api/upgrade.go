package api

import (
	"fmt"
	"strconv"
	"sync/atomic"
	"time"

	"privacygate/internal/model"
	"privacygate/internal/policy"
)

var idCounter atomic.Uint64

func newIDSeq() func() string {
	return func() string {
		n := idCounter.Add(1)
		return "rec-" + strconv.FormatUint(n, 10)
	}
}

// UpgradeResult reports what a strategy reload changed and how much stale
// cache was cleaned.
type UpgradeResult struct {
	ChangedPolicies     []policy.Snapshot `json:"changedPolicies"`
	CacheEntriesRemoved int               `json:"cacheEntriesRemoved"`
	CurrentVersions     map[string]string `json:"currentVersions"`
	ReloadedAt          string            `json:"reloadedAt"`
}

// UpgradePolicies reloads the strategy file, invalidates cache entries that
// carry an outdated strategy version and clears everything when a policy
// actually changed (strategy upgrade cleans old cache).
func (s *Service) UpgradePolicies() (UpgradeResult, error) {
	changed, err := s.store.Reload()
	if err != nil {
		return UpgradeResult{}, err
	}

	current := map[string]string{}
	for _, p := range s.store.List() {
		current[p.ID] = versionTag(p.SnapshotOf())
	}

	removed := 0
	if len(changed) > 0 {
		removed, err = s.cache.Clear()
		if err != nil {
			return UpgradeResult{}, fmt.Errorf("clear stale cache: %w", err)
		}
	} else {
		removed, err = s.cache.InvalidateVersion(current)
		if err != nil {
			return UpgradeResult{}, fmt.Errorf("invalidate stale cache: %w", err)
		}
	}

	return UpgradeResult{
		ChangedPolicies:     changed,
		CacheEntriesRemoved: removed,
		CurrentVersions:     current,
		ReloadedAt:          time.Now().UTC().Format(time.RFC3339Nano),
	}, nil
}

// AuditRecords returns persisted mask-hit and strategy-snapshot records.
func (s *Service) AuditRecords() ([]model.AuditRecord, error) {
	reader, ok := s.audit.(interface {
		ReadAll() ([]model.AuditRecord, error)
	})
	if !ok {
		return nil, fmt.Errorf("audit sink does not support reads")
	}
	return reader.ReadAll()
}

// Policies returns the active strategy set for inspection.
func (s *Service) Policies() []policy.Policy {
	return s.store.List()
}
