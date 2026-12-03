package control

import (
	"fmt"

	"takeover/internal/domain"
)

// Takeover transfers control from the model to a human operator. The model
// immediately loses the ability to run side effects. The operator-facing
// context snapshot is returned along with the persisted handover record.
func (s *Service) Takeover(actor domain.Principal, sessionID, reason string) (*HandoverContext, *domain.HandoverRecord, error) {
	if err := require(s.perms, actor, PermTakeover); err != nil {
		return nil, nil, err
	}
	s.store.Lock()
	defer s.store.Unlock()

	session, err := s.findSessionLocked(sessionID)
	if err != nil {
		return nil, nil, err
	}
	if session.Control == domain.ControlHuman {
		return nil, nil, fmt.Errorf("%w: session already under human control", domain.ErrHumanInControl)
	}

	now := s.now()
	record := domain.HandoverRecord{
		ID:        domain.NewID("hand"),
		SessionID: sessionID,
		Kind:      domain.HandoverTakeover,
		FromState: domain.ControlModel,
		ToState:   domain.ControlHuman,
		Actor:     actor,
		Reason:    reason,
		At:        now,
	}
	s.handovers = append(s.handovers, record)

	session.Control = domain.ControlHuman
	session.TakeoverAt = &now
	session.HeldBy = &actor
	session.UpdatedAt = now
	if err := s.persist(); err != nil {
		return nil, nil, err
	}
	return s.buildContextLocked(session), &record, nil
}

// DecideApproval lets the human approve or reject a pending step while in
// control.
func (s *Service) DecideApproval(actor domain.Principal, approvalID string, approve bool, comment string) (*domain.ApprovalStep, error) {
	if err := require(s.perms, actor, PermApprovalDecide); err != nil {
		return nil, err
	}
	s.store.Lock()
	defer s.store.Unlock()

	step, err := s.findApprovalLocked(approvalID)
	if err != nil {
		return nil, err
	}
	session, err := s.findSessionLocked(step.SessionID)
	if err != nil {
		return nil, err
	}
	if session.Control != domain.ControlHuman {
		return nil, domain.ErrModelInControl
	}
	if step.Status != domain.StepPending {
		return nil, fmt.Errorf("%w: %q is %s", domain.ErrNotPending, step.Name, step.Status)
	}

	now := s.now()
	step.Status = domain.StepApproved
	if !approve {
		step.Status = domain.StepRejected
	}
	step.Decided = &now
	step.Decider = actor.ID
	step.Comment = comment
	session.UpdatedAt = now
	if err := s.persist(); err != nil {
		return nil, err
	}
	return step, nil
}

// ReturnControl hands authority back to the model. State and permissions
// are re-validated first; any failed check keeps control with the human
// and returns ErrRevalidationFailed plus the full report.
func (s *Service) ReturnControl(actor domain.Principal, sessionID, reason string) (*domain.RevalidationReport, *domain.HandoverRecord, error) {
	if err := require(s.perms, actor, PermReturnControl); err != nil {
		return nil, nil, err
	}
	s.store.Lock()
	defer s.store.Unlock()

	session, err := s.findSessionLocked(sessionID)
	if err != nil {
		return nil, nil, err
	}
	if session.Control != domain.ControlHuman {
		return nil, nil, fmt.Errorf("%w: session is not under human control", domain.ErrModelInControl)
	}

	report := s.revalidateLocked(session, actor)
	now := s.now()

	record := domain.HandoverRecord{
		ID:        domain.NewID("hand"),
		SessionID: sessionID,
		Kind:      domain.HandoverReturn,
		FromState: domain.ControlHuman,
		ToState:   domain.ControlModel,
		Actor:     actor,
		Reason:    reason,
		At:        now,
		Report:    report,
	}
	s.handovers = append(s.handovers, record)

	if report.Status == domain.RevalidationFailed {
		session.LastReport = report
		session.UpdatedAt = now
		if err := s.persist(); err != nil {
			return nil, nil, err
		}
		return report, &record, domain.ErrRevalidationFailed
	}

	session.Control = domain.ControlModel
	session.ReturnedAt = &now
	session.HeldBy = nil
	session.LastReport = report
	session.UpdatedAt = now
	if err := s.persist(); err != nil {
		return nil, nil, err
	}
	return report, &record, nil
}

// buildContextLocked assembles the operator snapshot; caller holds a lock.
func (s *Service) buildContextLocked(session *domain.Session) *HandoverContext {
	ctx := &HandoverContext{
		SessionID:        session.ID,
		ControlState:     session.Control,
		CurrentGoal:      session.Objective,
		PlanSource:       session.PlanSource,
		TakenOverAt:      session.TakeoverAt,
		CompletedActions: []domain.Action{},
		FailureReasons:   []domain.Failure{},
		PendingApprovals: []domain.ApprovalStep{},
	}
	for _, action := range s.actions {
		if action.SessionID == session.ID {
			ctx.CompletedActions = append(ctx.CompletedActions, action)
		}
	}
	for _, failure := range s.failures {
		if failure.SessionID == session.ID {
			ctx.FailureReasons = append(ctx.FailureReasons, failure)
		}
	}
	for _, step := range s.approvals {
		if step.SessionID == session.ID && step.Status == domain.StepPending {
			ctx.PendingApprovals = append(ctx.PendingApprovals, step)
		}
	}
	return ctx
}
