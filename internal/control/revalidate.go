package control

import (
	"fmt"

	"takeover/internal/domain"
)

// revalidateLocked runs every state/permission check that must pass before
// control returns to the model. It never mutates control state; the caller
// decides what to do with the report.
func (s *Service) revalidateLocked(session *domain.Session, actor domain.Principal) *domain.RevalidationReport {
	now := s.now()
	report := &domain.RevalidationReport{
		SessionID: session.ID,
		Status:    domain.RevalidationPassed,
		Generated: now,
	}

	add := func(name string, ok bool, detail string) {
		status := domain.CheckPass
		if !ok {
			status = domain.CheckFail
			report.Status = domain.RevalidationFailed
		}
		report.Checks = append(report.Checks, domain.RevalidationCheck{
			Name:    name,
			Status:  status,
			Detail:  detail,
			Checked: now,
		})
	}

	// 1. The session must still be the live aggregate under human control.
	add("session.exists", session.ID != "", "session aggregate is present")
	add(
		"control.human_held",
		session.Control == domain.ControlHuman && session.HeldBy != nil,
		fmt.Sprintf("control=%s heldBy=%s", session.Control, safeHeldBy(session.HeldBy)),
	)

	// 2. The returning operator must still hold the return permission.
	add(
		"permission.return_control",
		s.perms.Can(actor, PermReturnControl),
		fmt.Sprintf("actor role=%s permission=%s", actor.Role, PermReturnControl),
	)

	// 3. The model must still be allowed to execute side effects.
	add(
		"permission.model_side_effect",
		s.perms.Can(domain.Principal{Role: RoleModel}, PermSideEffect),
		fmt.Sprintf("role=%s permission=%s", RoleModel, PermSideEffect),
	)

	// 4. The objective must still be present (goal not lost in handoff).
	add(
		"objective.present",
		session.Objective.Title != "",
		fmt.Sprintf("objective=%q", session.Objective.Title),
	)

	// 5. No pending approval may remain unresolved.
	pending := 0
	for _, step := range s.approvals {
		if step.SessionID == session.ID && step.Status == domain.StepPending {
			pending++
		}
	}
	add(
		"approvals.resolved",
		pending == 0,
		fmt.Sprintf("pendingApprovals=%d", pending),
	)

	return report
}
