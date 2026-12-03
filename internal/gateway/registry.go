// Package gateway owns the contract registry, the active-contract pointer and
// version-pinned request flights. A flight binds the exact contract snapshot
// it started with, so cutover/rollback never rewrites running requests.
package gateway

import (
	"errors"
	"sync"
	"time"

	"github.com/lsafjasf/20261204/contractgate/internal/contract"
)

// Contract versions used by the migration.
const (
	V1 = "1.0.0"
	V2 = "2.0.0"
)

// ErrUnknownVersion is returned when a version is not registered.
var ErrUnknownVersion = errors.New("unknown contract version")

// Registry is the concurrency-safe contract pointer table.
type Registry struct {
	mu       sync.RWMutex
	bindings map[string]*contract.Contract
	active   string
	flights  map[string]*Flight
}

// NewRegistry registers v1 and v2 and points the active contract at v1.
func NewRegistry(v1, v2 *contract.Contract) *Registry {
	return &Registry{
		bindings: map[string]*contract.Contract{V1: v1, V2: v2},
		active:   V1,
		flights:  map[string]*Flight{},
	}
}

// Active returns the currently published contract version.
func (r *Registry) Active() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.active
}

// SetActive switches the published pointer (cutover to v2 or rollback to v1).
func (r *Registry) SetActive(version string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.bindings[version]; !ok {
		return ErrUnknownVersion
	}
	r.active = version
	return nil
}

// Binding returns the immutable contract snapshot for a version.
func (r *Registry) Binding(version string) (*contract.Contract, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.bindings[version]
	if !ok {
		return nil, ErrUnknownVersion
	}
	return c, nil
}

// BeginFlight binds a new request to the contract version it negotiates at
// entry. The binding is a snapshot pointer and is unaffected by later cuts.
func (r *Registry) BeginFlight(id, version string) (*Flight, error) {
	c, err := r.Binding(version)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	f := &Flight{
		ID: id, StartedAt: time.Now().UTC(), BoundVersion: version,
		ActiveAtStart: r.active, contract: c, Status: "running",
	}
	r.flights[id] = f
	return f, nil
}

// Flight is one in-flight request bound to a contract snapshot.
type Flight struct {
	ID            string    `json:"id"`
	StartedAt     time.Time `json:"started_at"`
	BoundVersion  string    `json:"bound_version"`
	ActiveAtStart string    `json:"active_at_start"`
	Status        string    `json:"status"`
	contract      *contract.Contract
	mu            sync.Mutex
}

// BoundContractVersion reports the pinned version.
func (f *Flight) BoundContractVersion() string { return f.BoundVersion }

// Validate checks a document against the flight's pinned contract, not the
// registry's current active pointer.
func (f *Flight) Validate(raw []byte) ([]contract.Failure, error) {
	return contract.ValidateDocument(raw, f.contract)
}

// StrictDecode decodes into the typed struct of the pinned contract.
func (f *Flight) StrictDecode(raw []byte, dst any) error {
	return contract.StrictDecode(raw, dst)
}

// MarkCompleted records terminal status.
func (f *Flight) MarkCompleted(status string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Status = status
}
