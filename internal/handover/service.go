package handover

import (
	"fmt"
	"time"

	"handover/internal/domain"
	"handover/internal/mockenv"
	"handover/internal/store"
)

// Service owns the handover lifecycle and all persisted collections.
type Service struct {
	store *store.FileStore
	mock  *mockenv.Provider
	now   func() time.Time
	uid   string

	sessions      []domain.Session
	goals         []domain.Goal
	contexts      []domain.ContextItem
	memories      []domain.Memory
	checkpoints   []domain.Checkpoint
	permissions   []domain.PermissionEntry
	packages      []domain.HandoverPackage
	confirmations []domain.Confirmation
	restores      []domain.RestoreReport
	audit         []domain.AuditEvent
}

// Option configures a Service.
type Option func(*Service)

// WithMock overrides the local version/permission mock provider.
func WithMock(p *mockenv.Provider) Option {
	return func(s *Service) { s.mock = p }
}

// WithClock overrides the time source for deterministic tests.
func WithClock(now func() time.Time) Option {
	return func(s *Service) { s.now = now }
}

// WithUID labels seeded sessions with the feedback job UID.
func WithUID(uid string) Option {
	return func(s *Service) { s.uid = uid }
}

// NewService opens (or creates) the JSON data directory and loads every
// collection.
func NewService(dataDir string, opts ...Option) (*Service, error) {
	fs, err := store.New(dataDir)
	if err != nil {
		return nil, err
	}
	s := &Service{
		store: fs,
		mock:  mockenv.New(),
		now:   func() time.Time { return time.Now().UTC() },
		uid:   "4-0060",
	}
	for _, opt := range opts {
		opt(s)
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

// Store exposes the underlying file store (diagnostics/manifest).
func (s *Service) Store() *store.FileStore { return s.store }

// Mock exposes the local mock provider (version checks).
func (s *Service) Mock() *mockenv.Provider { return s.mock }

func (s *Service) load() error {
	loaders := []struct {
		col string
		out any
	}{
		{store.ColSessions, &s.sessions},
		{store.ColGoals, &s.goals},
		{store.ColContext, &s.contexts},
		{store.ColMemories, &s.memories},
		{store.ColCheckpoints, &s.checkpoints},
		{store.ColPermissions, &s.permissions},
		{store.ColPackages, &s.packages},
		{store.ColConfirmations, &s.confirmations},
		{store.ColRestores, &s.restores},
		{store.ColAudit, &s.audit},
	}
	for _, l := range loaders {
		if err := s.store.Load(l.col, l.out); err != nil {
			return err
		}
	}
	return nil
}

// persistLocked writes every collection atomically. Callers hold the write
// lock (or run single-threaded seeding under Lock).
func (s *Service) persistLocked() error {
	saves := []struct {
		col   string
		value any
	}{
		{store.ColSessions, s.sessions},
		{store.ColGoals, s.goals},
		{store.ColContext, s.contexts},
		{store.ColMemories, s.memories},
		{store.ColCheckpoints, s.checkpoints},
		{store.ColPermissions, s.permissions},
		{store.ColPackages, s.packages},
		{store.ColConfirmations, s.confirmations},
		{store.ColRestores, s.restores},
		{store.ColAudit, s.audit},
	}
	for _, sv := range saves {
		if err := s.store.Save(sv.col, sv.value); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) appendAuditLocked(kind, message string, actor *domain.Principal, pkgID, sessionID string, details map[string]any) {
	evt := domain.AuditEvent{
		ID:        domain.NewID("aud"),
		At:        s.now(),
		Kind:      kind,
		PackageID: pkgID,
		SessionID: sessionID,
		Actor:     actor,
		Message:   message,
		Details:   details,
	}
	s.audit = append(s.audit, evt)
}

func (s *Service) findSessionLocked(id string) (*domain.Session, error) {
	for i := range s.sessions {
		if s.sessions[i].ID == id {
			return &s.sessions[i], nil
		}
	}
	return nil, fmt.Errorf("%w: session %q", domain.ErrNotFound, id)
}

func (s *Service) findPackageLocked(id string) (*domain.HandoverPackage, error) {
	for i := range s.packages {
		if s.packages[i].ID == id {
			return &s.packages[i], nil
		}
	}
	return nil, fmt.Errorf("%w: package %q", domain.ErrNotFound, id)
}

// ListSessions returns all sessions (newest first by creation is not required;
// stored order is chronological).
func (s *Service) ListSessions() []domain.Session {
	s.store.RLock()
	defer s.store.RUnlock()
	return append([]domain.Session(nil), s.sessions...)
}

// GetSession returns one session.
func (s *Service) GetSession(id string) (*domain.Session, error) {
	s.store.RLock()
	defer s.store.RUnlock()
	return s.findSessionLocked(id)
}

// ListPackages returns all handover packages.
func (s *Service) ListPackages() []domain.HandoverPackage {
	s.store.RLock()
	defer s.store.RUnlock()
	return append([]domain.HandoverPackage(nil), s.packages...)
}

// GetPackage returns one package with its full bundle and decisions.
func (s *Service) GetPackage(id string) (*domain.HandoverPackage, error) {
	s.store.RLock()
	defer s.store.RUnlock()
	return s.findPackageLocked(id)
}

// ListAudit returns audit events, optionally filtered by package id.
func (s *Service) ListAudit(packageID string) []domain.AuditEvent {
	s.store.RLock()
	defer s.store.RUnlock()
	out := make([]domain.AuditEvent, 0, len(s.audit))
	for _, e := range s.audit {
		if packageID == "" || e.PackageID == packageID {
			out = append(out, e)
		}
	}
	return out
}

// CollectionCounts returns record counts per JSON collection for diagnostics.
func (s *Service) CollectionCounts() map[string]int {
	s.store.RLock()
	defer s.store.RUnlock()
	return map[string]int{
		store.ColSessions:      len(s.sessions),
		store.ColGoals:         len(s.goals),
		store.ColContext:       len(s.contexts),
		store.ColMemories:      len(s.memories),
		store.ColCheckpoints:   len(s.checkpoints),
		store.ColPermissions:   len(s.permissions),
		store.ColPackages:      len(s.packages),
		store.ColConfirmations: len(s.confirmations),
		store.ColRestores:      len(s.restores),
		store.ColAudit:         len(s.audit),
	}
}
