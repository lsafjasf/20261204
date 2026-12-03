// Package control implements the model-to-human takeover state machine,
// side-effect blocking, and re-validation on return. It uses only the Go
// standard library and persists all data to JSON files via the store.
package control

import (
	"fmt"
	"time"

	"takeover/internal/domain"
	"takeover/internal/mockplan"
	"takeover/internal/store"
)

// Service owns the takeover lifecycle and all persisted collections.
type Service struct {
	store *store.FileStore
	plans mockplan.PlanProvider
	perms PermissionValidator
	now   func() time.Time

	sessions  []domain.Session
	actions   []domain.Action
	failures  []domain.Failure
	approvals []domain.ApprovalStep
	handovers []domain.HandoverRecord
}

// NewService loads every JSON collection from dir and returns a ready
// service backed by the mock plan provider and the default permission
// policy.
func NewService(dir string) (*Service, error) {
	fs, err := store.New(dir)
	if err != nil {
		return nil, err
	}
	svc := &Service{
		store: fs,
		plans: mockplan.New(),
		perms: DefaultPolicy(),
		now:   func() time.Time { return time.Now().UTC() },
	}
	if err := svc.load(); err != nil {
		return nil, err
	}
	return svc, nil
}

// WithPlanProvider overrides the plan source (mainly for tests).
func (s *Service) WithPlanProvider(p mockplan.PlanProvider) *Service {
	s.plans = p
	return s
}

// WithPermissionValidator overrides the permission policy.
func (s *Service) WithPermissionValidator(v PermissionValidator) *Service {
	s.perms = v
	return s
}

// WithClock overrides the time source for deterministic tests.
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

func (s *Service) load() error {
	if err := s.store.Load(store.ColSessions, &s.sessions); err != nil {
		return err
	}
	if err := s.store.Load(store.ColActions, &s.actions); err != nil {
		return err
	}
	if err := s.store.Load(store.ColFailures, &s.failures); err != nil {
		return err
	}
	if err := s.store.Load(store.ColApprovals, &s.approvals); err != nil {
		return err
	}
	if err := s.store.Load(store.ColHandovers, &s.handovers); err != nil {
		return err
	}
	return nil
}

// persist writes every collection. Callers must hold the store write lock.
func (s *Service) persist() error {
	if err := s.store.Save(store.ColSessions, s.sessions); err != nil {
		return err
	}
	if err := s.store.Save(store.ColActions, s.actions); err != nil {
		return err
	}
	if err := s.store.Save(store.ColFailures, s.failures); err != nil {
		return err
	}
	if err := s.store.Save(store.ColApprovals, s.approvals); err != nil {
		return err
	}
	if err := s.store.Save(store.ColHandovers, s.handovers); err != nil {
		return err
	}
	return nil
}

func (s *Service) findSessionLocked(id string) (*domain.Session, error) {
	for i := range s.sessions {
		if s.sessions[i].ID == id {
			return &s.sessions[i], nil
		}
	}
	return nil, fmt.Errorf("%w: session %q", domain.ErrNotFound, id)
}

func (s *Service) findApprovalLocked(id string) (*domain.ApprovalStep, error) {
	for i := range s.approvals {
		if s.approvals[i].ID == id {
			return &s.approvals[i], nil
		}
	}
	return nil, fmt.Errorf("%w: approval %q", domain.ErrNotFound, id)
}
