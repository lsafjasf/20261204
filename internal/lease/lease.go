// Package lease implements single-executor leases for long-running tasks.
//
// A lease is held by at most one executor at any instant. Each successful
// (re)acquisition returns a monotonically increasing fencing token. Writes to
// task state must present the token; an executor whose lease has been taken
// over is rejected even if it never observed the expiry.
package lease

import (
	"errors"
	"time"
)

// Phase is the lifecycle phase of a lease.
type Phase string

const (
	// PhaseActive means the current holder may renew and write.
	PhaseActive Phase = "active"
	// PhaseExpired means the TTL elapsed without a renewal.
	PhaseExpired Phase = "expired"
	// PhaseReleased means the holder released the lease cleanly (e.g. done).
	PhaseReleased Phase = "released"
	// PhaseCanceled means the user canceled the owning task.
	PhaseCanceled Phase = "canceled"
)

// Lease is the persisted lease document for one task.
type Lease struct {
	// Version is the document revision managed by the JSON store.
	Version int64 `json:"version"`
	// TaskID identifies the owned task.
	TaskID string `json:"task_id"`
	// ExecutorID is the current holder.
	ExecutorID string `json:"executor_id"`
	// FencingToken increases on every acquisition and takeover.
	FencingToken uint64 `json:"fencing_token"`
	// Phase is the current lifecycle phase.
	Phase Phase `json:"phase"`
	// AcquiredAt is when the current holder acquired the lease.
	AcquiredAt time.Time `json:"acquired_at"`
	// RenewedAt is the last successful renewal.
	RenewedAt time.Time `json:"renewed_at"`
	// ExpiresAt is the end of the current validity window.
	ExpiresAt time.Time `json:"expires_at"`
	// TTL is the validity window granted on each renewal.
	TTL time.Duration `json:"ttl_nanos"`
	// Generations counts how many distinct holders ever owned the lease.
	Generations int `json:"generations"`
}

// Valid reports whether the lease is currently held at now.
func (l *Lease) Valid(now time.Time) bool {
	return l.Phase == PhaseActive && now.Before(l.ExpiresAt)
}

// Sentinel errors returned by the manager.
var (
	// ErrNotLeaseHolder means the caller does not own an active lease.
	ErrNotLeaseHolder = errors.New("lease: caller is not the active lease holder")
	// ErrFencingViolation means the presented fencing token is stale.
	ErrFencingViolation = errors.New("lease: stale fencing token rejected")
	// ErrLeaseHeld means acquisition failed while another holder is valid.
	ErrLeaseHeld = errors.New("lease: task is already leased to another executor")
	// ErrLeaseCanceled means the task was canceled and can no longer run.
	ErrLeaseCanceled = errors.New("lease: task has been canceled")
	// ErrLeaseNotFound means no lease exists for the task yet.
	ErrLeaseNotFound = errors.New("lease: no lease for task")
)
