package control

import (
	"time"

	"takeover/internal/domain"
)

// HandoverContext is the complete package handed to a human operator on
// takeover: current goal, already-performed actions, why things failed,
// and the steps still awaiting approval.
type HandoverContext struct {
	SessionID        string                `json:"sessionId"`
	ControlState     domain.ControlState   `json:"controlState"`
	CurrentGoal      domain.Objective      `json:"currentGoal"`
	PlanSource       string                `json:"planSource"`
	CompletedActions []domain.Action       `json:"completedActions"`
	FailureReasons   []domain.Failure      `json:"failureReasons"`
	PendingApprovals []domain.ApprovalStep `json:"pendingApprovals"`
	TakenOverAt      *time.Time            `json:"takenOverAt,omitempty"`
}

// CreateSession pulls the current plan from the local mock, seeds the
// pending approval steps and stores the new session with the model in
// control.
func (s *Service) CreateSession(actor domain.Principal) (*domain.Session, error) {
	if err := require(s.perms, actor, PermSessionCreate); err != nil {
		return nil, err
	}
	plan, err := s.plans.CurrentPlan()
	if err != nil {
		return nil, err
	}

	s.store.Lock()
	defer s.store.Unlock()

	now := s.now()
	session := domain.Session{
		ID:         domain.NewID("sess"),
		Objective:  plan.Objective,
		Control:    domain.ControlModel,
		PlanSource: plan.Source,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	s.sessions = append(s.sessions, session)

	for _, step := range plan.PlannedSteps {
		if !step.RequiresApproval {
			continue
		}
		s.approvals = append(s.approvals, domain.ApprovalStep{
			ID:        domain.NewID("appr"),
			SessionID: session.ID,
			Name:      step.Name,
			Detail:    step.Detail,
			Risk:      step.Risk,
			Status:    domain.StepPending,
			Required:  true,
			Created:   now,
		})
	}
	if err := s.persist(); err != nil {
		return nil, err
	}
	return &session, nil
}

// GetSession returns one session by id.
func (s *Service) GetSession(id string) (*domain.Session, error) {
	s.store.RLock()
	defer s.store.RUnlock()
	return s.findSessionLocked(id)
}

// HandoverContext builds the operator-facing context snapshot for a
// session, regardless of current control state.
func (s *Service) HandoverContext(actor domain.Principal, sessionID string) (*HandoverContext, error) {
	if err := require(s.perms, actor, PermContextRead); err != nil {
		return nil, err
	}
	s.store.RLock()
	defer s.store.RUnlock()

	session, err := s.findSessionLocked(sessionID)
	if err != nil {
		return nil, err
	}
	ctx := &HandoverContext{
		SessionID:    session.ID,
		ControlState: session.Control,
		CurrentGoal:  session.Objective,
		PlanSource:   session.PlanSource,
	}
	if session.TakeoverAt != nil {
		taken := *session.TakeoverAt
		ctx.TakenOverAt = &taken
	}
	ctx.CompletedActions = []domain.Action{}
	ctx.FailureReasons = []domain.Failure{}
	ctx.PendingApprovals = []domain.ApprovalStep{}
	for _, action := range s.actions {
		if action.SessionID == sessionID {
			ctx.CompletedActions = append(ctx.CompletedActions, action)
		}
	}
	for _, failure := range s.failures {
		if failure.SessionID == sessionID {
			ctx.FailureReasons = append(ctx.FailureReasons, failure)
		}
	}
	for _, step := range s.approvals {
		if step.SessionID == sessionID && step.Status == domain.StepPending {
			ctx.PendingApprovals = append(ctx.PendingApprovals, step)
		}
	}
	return ctx, nil
}

// CurrentPlan exposes the mock plan to the console.
func (s *Service) CurrentPlan(actor domain.Principal) (domain.Plan, error) {
	if err := require(s.perms, actor, PermPlanRead); err != nil {
		return domain.Plan{}, err
	}
	return s.plans.CurrentPlan()
}
