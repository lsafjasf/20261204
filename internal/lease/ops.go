package lease

import (
	"errors"
	"fmt"
	"time"
)

// Renew extends the validity window for a holder presenting its fencing token.
func (m *Manager) Renew(taskID, executorID string, fencingToken uint64) (*Grant, error) {
	release, err := m.store.Lock("task:" + taskID)
	if err != nil {
		return nil, err
	}
	defer release()

	now := m.now()
	doc, err := m.requireWritable(taskID, executorID, fencingToken, now)
	if err != nil {
		return nil, err
	}
	doc.RenewedAt = now
	doc.ExpiresAt = now.Add(doc.TTL)
	if err := m.save(taskID, doc); err != nil {
		return nil, err
	}
	return m.grant(doc, false), nil
}

// CheckWritable validates that executorID still owns an active lease and that
// fencingToken matches the current generation. It is the guard every state
// write must pass before mutating task documents.
func (m *Manager) CheckWritable(taskID, executorID string, fencingToken uint64) error {
	release, err := m.store.Lock("task:" + taskID)
	if err != nil {
		return err
	}
	defer release()
	_, err = m.requireWritable(taskID, executorID, fencingToken, m.now())
	return err
}

func (m *Manager) requireWritable(taskID, executorID string, token uint64, now time.Time) (*Lease, error) {
	doc, err := m.load(taskID)
	if err != nil {
		return nil, err
	}
	if doc.Phase != PhaseActive {
		return nil, fmt.Errorf("%w: lease %s", ErrNotLeaseHolder, doc.Phase)
	}
	if !now.Before(doc.ExpiresAt) {
		doc.Phase = PhaseExpired
		if err := m.save(taskID, doc); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%w: lease expired at %s", ErrNotLeaseHolder, doc.ExpiresAt)
	}
	// A stale fencing token is the definitive fencing violation: check it
	// before identity so a fenced-off former holder always gets this error.
	if doc.FencingToken != token {
		return nil, fmt.Errorf("%w: presented %d, current %d",
			ErrFencingViolation, token, doc.FencingToken)
	}
	if doc.ExecutorID != executorID {
		return nil, fmt.Errorf("%w: held by %s", ErrNotLeaseHolder, doc.ExecutorID)
	}
	return doc, nil
}

// Release ends the holder's lease cleanly, allowing immediate reacquisition.
func (m *Manager) Release(taskID, executorID string, fencingToken uint64) error {
	release, err := m.store.Lock("task:" + taskID)
	if err != nil {
		return err
	}
	defer release()

	doc, err := m.load(taskID)
	if err != nil {
		return err
	}
	if doc.ExecutorID != executorID || doc.FencingToken != fencingToken {
		return ErrFencingViolation
	}
	doc.Phase = PhaseReleased
	doc.ExpiresAt = m.now()
	return m.save(taskID, doc)
}

// Cancel terminates the lease for a user-canceled task. No further
// acquisition, renewal or fenced write can succeed afterward.
func (m *Manager) Cancel(taskID string) error {
	release, err := m.store.Lock("task:" + taskID)
	if err != nil {
		return err
	}
	defer release()

	doc, err := m.load(taskID)
	if errors.Is(err, ErrLeaseNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	doc.Phase = PhaseCanceled
	doc.ExpiresAt = m.now()
	return m.save(taskID, doc)
}

// IsCanceled reports whether the task lease was canceled.
func (m *Manager) IsCanceled(taskID string) (bool, error) {
	doc, err := m.load(taskID)
	if errors.Is(err, ErrLeaseNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return doc.Phase == PhaseCanceled, nil
}

// Get returns the persisted lease for a task.
func (m *Manager) Get(taskID string) (*Lease, error) {
	release, err := m.store.Lock("task:" + taskID)
	if err != nil {
		return nil, err
	}
	defer release()
	return m.load(taskID)
}

// Takeovers returns the immutable takeover history for a task.
func (m *Manager) Takeovers(taskID string) ([]TakeoverRecord, error) {
	var records []TakeoverRecord
	if err := m.store.ReadHistoryJSON(historyKey(taskID), &records); err != nil {
		return nil, err
	}
	return records, nil
}
