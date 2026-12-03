package lease

import "time"

// ManagerRenewer adapts *Manager to the clock-aware Renewer interface used by
// executors. The at argument is accepted to satisfy the interface; the manager
// applies its own (injectable) clock so time stays centralized.
type ManagerRenewer struct{ Manager *Manager }

// Renew implements Renewer.
func (r ManagerRenewer) Renew(taskID, executorID string, token uint64, at time.Time) (*Grant, error) {
	return r.Manager.Renew(taskID, executorID, token)
}

// AsRenewer returns a clock-aware Renewer backed by the manager.
func (m *Manager) AsRenewer() ManagerRenewer { return ManagerRenewer{Manager: m} }
