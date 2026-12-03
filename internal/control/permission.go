package control

import (
	"fmt"

	"takeover/internal/domain"
)

// Permission identifiers used across the takeover flow.
const (
	PermSessionCreate  = "session.create"
	PermPlanRead       = "plan.read"
	PermContextRead    = "context.read"
	PermActionRecord   = "action.record"
	PermFailureRecord  = "failure.record"
	PermSideEffect     = "sideeffect.execute"
	PermTakeover       = "control.takeover"
	PermReturnControl  = "control.return"
	PermApprovalDecide = "approval.decide"
	PermHandoverSearch = "handover.search"
)

// Role identifiers.
const (
	RoleModel = "model"
	RoleHuman = "human"
)

// PermissionValidator asserts that a principal may perform an action.
type PermissionValidator interface {
	Can(principal domain.Principal, permission string) bool
}

// PolicyValidator is an in-memory role -> permission policy.
type PolicyValidator struct {
	grants map[string]map[string]bool
}

// NewPolicyValidator builds an empty policy.
func NewPolicyValidator() *PolicyValidator {
	return &PolicyValidator{grants: map[string]map[string]bool{}}
}

// DefaultPolicy returns the baseline role policy for the takeover service.
func DefaultPolicy() *PolicyValidator {
	v := NewPolicyValidator()
	v.Grant(RoleModel,
		PermSessionCreate, PermPlanRead, PermContextRead,
		PermActionRecord, PermFailureRecord, PermSideEffect,
		PermHandoverSearch,
	)
	v.Grant(RoleHuman,
		PermPlanRead, PermContextRead, PermTakeover,
		PermReturnControl, PermApprovalDecide, PermHandoverSearch,
	)
	return v
}

// Grant adds permissions to a role.
func (p *PolicyValidator) Grant(role string, permissions ...string) {
	if p.grants[role] == nil {
		p.grants[role] = map[string]bool{}
	}
	for _, perm := range permissions {
		p.grants[role][perm] = true
	}
}

// Can reports whether the principal's role holds the permission.
func (p *PolicyValidator) Can(principal domain.Principal, permission string) bool {
	rolePerms, ok := p.grants[principal.Role]
	if !ok {
		return false
	}
	return rolePerms[permission]
}

// require wraps a permission check into the domain sentinel error.
func require(v PermissionValidator, principal domain.Principal, permission string) error {
	if !v.Can(principal, permission) {
		return fmt.Errorf("%w: role %q lacks %q", domain.ErrPermissionDenied, principal.Role, permission)
	}
	return nil
}
