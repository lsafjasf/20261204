package control

import (
	"fmt"

	"takeover/internal/domain"
)

// RecordActionInput carries a model-performed action and, when it failed,
// the reason to persist alongside it.
type RecordActionInput struct {
	Name    string
	Summary string
	Status  domain.ActionStatus
	Reason  string
	Detail  string
}

// RecordAction persists a completed/failed action. Failed actions also
// produce a failure-reason record. Only the model role may record actions,
// and only while the model holds control.
func (s *Service) RecordAction(actor domain.Principal, sessionID string, in RecordActionInput) (*domain.Action, error) {
	if err := require(s.perms, actor, PermActionRecord); err != nil {
		return nil, err
	}
	if in.Name == "" {
		return nil, fmt.Errorf("%w: action name is required", domain.ErrInvalidArgument)
	}
	if in.Status != domain.ActionCompleted && in.Status != domain.ActionFailed {
		return nil, fmt.Errorf("%w: status must be completed or failed", domain.ErrInvalidArgument)
	}

	s.store.Lock()
	defer s.store.Unlock()

	session, err := s.findSessionLocked(sessionID)
	if err != nil {
		return nil, err
	}
	if session.Control != domain.ControlModel {
		return nil, fmt.Errorf("%w: cannot record action during human control", domain.ErrHumanInControl)
	}

	now := s.now()
	action := domain.Action{
		ID:        domain.NewID("act"),
		SessionID: sessionID,
		Name:      in.Name,
		Summary:   in.Summary,
		Status:    in.Status,
		Actor:     actor.ID,
		Occurred:  now,
	}
	s.actions = append(s.actions, action)

	if in.Status == domain.ActionFailed {
		if in.Reason == "" {
			return nil, fmt.Errorf("%w: failed action requires a reason", domain.ErrInvalidArgument)
		}
		s.failures = append(s.failures, domain.Failure{
			ID:        domain.NewID("fail"),
			SessionID: sessionID,
			ActionID:  action.ID,
			Reason:    in.Reason,
			Detail:    in.Detail,
			Occurred:  now,
		})
	}
	session.UpdatedAt = now
	if err := s.persist(); err != nil {
		return nil, err
	}
	return &action, nil
}

// RecordFailure attaches a run-level failure reason not tied to a single
// action (for example the trigger that forced a takeover).
func (s *Service) RecordFailure(actor domain.Principal, sessionID, reason, detail string) (*domain.Failure, error) {
	if err := require(s.perms, actor, PermFailureRecord); err != nil {
		return nil, err
	}
	if reason == "" {
		return nil, fmt.Errorf("%w: failure reason is required", domain.ErrInvalidArgument)
	}
	s.store.Lock()
	defer s.store.Unlock()

	session, err := s.findSessionLocked(sessionID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	failure := domain.Failure{
		ID:        domain.NewID("fail"),
		SessionID: sessionID,
		Reason:    reason,
		Detail:    detail,
		Occurred:  now,
	}
	s.failures = append(s.failures, failure)
	session.UpdatedAt = now
	if err := s.persist(); err != nil {
		return nil, err
	}
	return &failure, nil
}

// SideEffectResult reports the outcome of a requested model side effect.
type SideEffectResult struct {
	Allowed bool            `json:"allowed"`
	Action  *domain.Action  `json:"action,omitempty"`
	Blocked *domain.Failure `json:"blockedFailure,omitempty"`
	Message string          `json:"message"`
}

// ExecuteSideEffect is the gate every model side effect must pass. While
// a human holds control the effect is blocked, no side effect runs, and a
// failure record documents the attempt.
func (s *Service) ExecuteSideEffect(actor domain.Principal, sessionID, name, summary string) (*SideEffectResult, error) {
	if err := require(s.perms, actor, PermSideEffect); err != nil {
		return nil, err
	}
	s.store.Lock()
	defer s.store.Unlock()

	session, err := s.findSessionLocked(sessionID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	if session.Control != domain.ControlModel {
		failure := domain.Failure{
			ID:        domain.NewID("fail"),
			SessionID: sessionID,
			Reason:    "side_effect_blocked",
			Detail: fmt.Sprintf(
				"model side effect %q blocked because human operator %s holds control since %s",
				name, safeHeldBy(session.HeldBy), session.TakeoverAt,
			),
			Occurred: now,
		}
		s.failures = append(s.failures, failure)
		session.UpdatedAt = now
		if err := s.persist(); err != nil {
			return nil, err
		}
		return &SideEffectResult{
			Allowed: false,
			Blocked: &failure,
			Message: domain.ErrHumanInControl.Error(),
		}, nil
	}

	action := domain.Action{
		ID:        domain.NewID("act"),
		SessionID: sessionID,
		Name:      name,
		Summary:   summary,
		Status:    domain.ActionCompleted,
		Actor:     actor.ID,
		Occurred:  now,
	}
	s.actions = append(s.actions, action)
	session.UpdatedAt = now
	if err := s.persist(); err != nil {
		return nil, err
	}
	return &SideEffectResult{
		Allowed: true,
		Action:  &action,
		Message: "side effect executed",
	}, nil
}

func safeHeldBy(p *domain.Principal) string {
	if p == nil {
		return "unknown"
	}
	return p.ID
}
