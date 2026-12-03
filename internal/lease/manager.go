package lease

import (
	"errors"
	"fmt"
	"time"

	"longtask/internal/store"
)

// Clock returns the current time; injectable for deterministic tests.
type Clock func() time.Time

// Manager coordinates lease persistence against a JSON document store.
type Manager struct {
	store *store.Store
	now   Clock
}

// NewManager builds a Manager backed by s.
func NewManager(s *store.Store) *Manager {
	return &Manager{store: s, now: time.Now}
}

// WithClock returns a manager using the given clock.
func (m *Manager) WithClock(clock Clock) *Manager {
	cp := *m
	cp.now = clock
	return &cp
}

func leaseKey(taskID string) string   { return "tasks/" + taskID + "/lease" }
func historyKey(taskID string) string { return "tasks/" + taskID + "/takeovers" }

func (m *Manager) load(taskID string) (*Lease, error) {
	var doc Lease
	if err := m.store.ReadJSON(leaseKey(taskID), &doc); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrLeaseNotFound
		}
		return nil, err
	}
	return &doc, nil
}

func (m *Manager) save(taskID string, doc *Lease) error {
	version, err := m.store.WriteJSON(leaseKey(taskID), doc)
	if err != nil {
		return err
	}
	doc.Version = version
	return nil
}

// Acquire grants an active lease for taskID to executorID.
//
// It succeeds when no lease exists, the prior lease has expired, was released
// or canceled, or the same executor re-acquires its own still-valid lease.
// Expiry-driven ownership changes produce a takeover record and bump the
// fencing token so writes from the old executor are rejected.
func (m *Manager) Acquire(taskID, executorID string, ttl time.Duration) (*Grant, error) {
	if ttl <= 0 {
		return nil, fmt.Errorf("lease: ttl must be positive, got %s", ttl)
	}
	release, err := m.store.Lock("task:" + taskID)
	if err != nil {
		return nil, err
	}
	defer release()

	now := m.now()
	doc, err := m.load(taskID)
	switch {
	case errors.Is(err, ErrLeaseNotFound):
		doc = &Lease{
			TaskID: taskID, ExecutorID: executorID,
			FencingToken: 1, Phase: PhaseActive,
			AcquiredAt: now, RenewedAt: now, ExpiresAt: now.Add(ttl),
			TTL: ttl, Generations: 1,
		}
		if err := m.save(taskID, doc); err != nil {
			return nil, err
		}
		return m.grant(doc, false), nil
	case err != nil:
		return nil, err
	}

	switch {
	case doc.Phase == PhaseCanceled:
		return nil, ErrLeaseCanceled
	case doc.Valid(now) && doc.ExecutorID == executorID:
		return m.grant(doc, false), nil
	case doc.Valid(now):
		return nil, fmt.Errorf("%w: held by %s until %s",
			ErrLeaseHeld, doc.ExecutorID, doc.ExpiresAt.Format(time.RFC3339Nano))
	case doc.Phase == PhaseActive && !now.Before(doc.ExpiresAt):
		// Lazily mark a timed-out lease expired before takeover proceeds.
		doc.Phase = PhaseExpired
		if err := m.save(taskID, doc); err != nil {
			return nil, err
		}
	}

	previous := *doc
	takeover := previous.ExecutorID != executorID &&
		previous.Phase != PhaseReleased && previous.Phase != PhaseCanceled

	doc.ExecutorID = executorID
	doc.FencingToken++
	doc.Phase = PhaseActive
	doc.AcquiredAt = now
	doc.RenewedAt = now
	doc.ExpiresAt = now.Add(ttl)
	doc.TTL = ttl
	doc.Generations++
	if err := m.save(taskID, doc); err != nil {
		return nil, err
	}
	if takeover {
		record := TakeoverRecord{
			TaskID: taskID, FromExecutor: previous.ExecutorID, ToExecutor: executorID,
			FromToken: previous.FencingToken, ToToken: doc.FencingToken,
			PreviousPhase: previous.Phase, At: now, Reason: "expired",
		}
		if err := m.store.AppendJSON(historyKey(taskID), record); err != nil {
			return nil, err
		}
	}
	return m.grant(doc, takeover), nil
}

func (m *Manager) grant(doc *Lease, tookOver bool) *Grant {
	return &Grant{
		TaskID: doc.TaskID, ExecutorID: doc.ExecutorID,
		FencingToken: doc.FencingToken, ExpiresAt: doc.ExpiresAt,
		TookOver: tookOver,
	}
}
