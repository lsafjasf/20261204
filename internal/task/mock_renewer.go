package task

import (
	"errors"
	"sync"
	"time"

	"longtask/internal/lease"
)

// ErrMockRenewal is returned when the local mock injects a renewal failure.
var ErrMockRenewal = errors.New("mock renewer: simulated renewal failure")

// MockRenewer wraps a real lease.Renewer and can inject failures locally.
//
// It models a flaky lease service: FailNTimes makes the first N renewal
// attempts fail, FailFunc allows arbitrary predicates, and every call is
// counted for assertions. Successful calls are forwarded to the wrapped
// renewer so the real lease TTL is still maintained.
type MockRenewer struct {
	Wrapped lease.Renewer

	mu         sync.Mutex
	calls      int
	failNTimes int
	failFunc   func(attempt int, taskID string, at time.Time) bool
	lastError  error
}

// NewMockRenewer builds a mock around the production renewer.
func NewMockRenewer(wrapped lease.Renewer) *MockRenewer {
	return &MockRenewer{Wrapped: wrapped}
}

// FailNTimes configures the next n renewal attempts to fail.
func (m *MockRenewer) FailNTimes(n int) *MockRenewer {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failNTimes = n
	return m
}

// FailFunc installs a predicate deciding whether attempt (1-based) fails.
func (m *MockRenewer) FailFunc(fn func(attempt int, taskID string, at time.Time) bool) *MockRenewer {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failFunc = fn
	return m
}

// Renew implements lease.Renewer.
func (m *MockRenewer) Renew(taskID, executorID string, token uint64, at time.Time) (*lease.Grant, error) {
	m.mu.Lock()
	m.calls++
	attempt := m.calls
	shouldFail := false
	if m.failNTimes > 0 {
		m.failNTimes--
		shouldFail = true
	}
	if !shouldFail && m.failFunc != nil && m.failFunc(attempt, taskID, at) {
		shouldFail = true
	}
	m.mu.Unlock()

	if shouldFail {
		m.mu.Lock()
		m.lastError = ErrMockRenewal
		m.mu.Unlock()
		return nil, ErrMockRenewal
	}
	return m.Wrapped.Renew(taskID, executorID, token, at)
}

// Calls returns the total number of renewal attempts observed.
func (m *MockRenewer) Calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

// LastError returns the most recent injected failure, if any.
func (m *MockRenewer) LastError() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastError
}
