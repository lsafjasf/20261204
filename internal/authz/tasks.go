package authz

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"
)

// CreateTaskRequest declares an approved plan. All steps must use the same
// action and grant, so one user authorization cannot broaden into another.
type CreateTaskRequest struct {
	TenantID string          `json:"tenant_id"`
	UserID   string          `json:"user_id"`
	Action   string          `json:"action"`
	GrantID  string          `json:"grant_id"`
	Steps    []TaskStepInput `json:"steps"`
}

// TaskStepInput is one declared step; scopes may narrow but never widen the
// local least-privilege policy.
type TaskStepInput struct {
	Action string   `json:"action,omitempty"`
	Scopes []string `json:"scopes,omitempty"`
}

const maxTaskSteps = 25

// CreateTask validates the grant and snapshots the approved steps. Later
// revocation blocks any step that has not started.
func (s *Service) CreateTask(req CreateTaskRequest) (Task, error) {
	if err := ValidateID("tenant_id", req.TenantID); err != nil {
		return Task{}, err
	}
	if err := ValidateID("user_id", req.UserID); err != nil {
		return Task{}, err
	}
	if err := ValidateAction(req.Action); err != nil {
		return Task{}, err
	}
	if err := ValidateID("grant_id", req.GrantID); err != nil {
		return Task{}, err
	}
	if len(req.Steps) == 0 || len(req.Steps) > maxTaskSteps {
		return Task{}, fmt.Errorf("%w: task needs 1-%d steps", ErrValidation, maxTaskSteps)
	}
	suggestion, err := s.SuggestLeastPrivilege(req.Action)
	if err != nil {
		return Task{}, err
	}
	if err := s.store.HasActiveGrant(req.GrantID, req.UserID, req.TenantID, req.Action); err != nil {
		s.audit("task_denied", req.GrantID, req.UserID, req.TenantID, req.Action, err)
		return Task{}, err
	}
	ticket, err := s.store.Authorize(Check{
		GrantID:        req.GrantID,
		UserID:         req.UserID,
		TenantID:       req.TenantID,
		Action:         req.Action,
		RequiredScopes: suggestion.Scopes,
	})
	if err != nil {
		s.audit("task_denied", req.GrantID, req.UserID, req.TenantID, req.Action, err)
		return Task{}, err
	}
	if ticket.Grant.Provider != suggestion.Provider {
		return Task{}, fmt.Errorf("%w: grant provider does not match local policy", ErrAuthorization)
	}
	steps := make([]TaskStep, 0, len(req.Steps))
	for i, input := range req.Steps {
		action := input.Action
		if action == "" {
			action = req.Action
		}
		if action != req.Action {
			return Task{}, fmt.Errorf("%w: step %d action differs from task grant", ErrValidation, i)
		}
		if err := validRequestedScopes(input.Scopes, suggestion.Scopes); err != nil {
			return Task{}, err
		}
		steps = append(steps, TaskStep{
			Index:  i,
			Action: action,
			Scopes: slices.Clone(suggestion.Scopes),
			Status: "pending",
		})
	}
	taskID, err := newID("task_")
	if err != nil {
		return Task{}, err
	}
	task := &Task{
		ID:        taskID,
		GrantID:   req.GrantID,
		UserID:    req.UserID,
		TenantID:  req.TenantID,
		Steps:     steps,
		CreatedAt: nowUTC(),
	}
	s.tasksMu.Lock()
	s.tasks[task.ID] = task
	s.tasksMu.Unlock()
	s.audit("task_created", req.GrantID, req.UserID, req.TenantID, req.Action, nil)
	return cloneTask(task), nil
}

// RunStep executes exactly one pre-approved step. A step that entered
// execution before revocation may finish; a step that has not started is
// blocked immediately when revocation happens.
func (s *Service) RunStep(ctx context.Context, taskID string, index int) (InvokeResult, error) {
	if err := ValidateID("task_id", taskID); err != nil {
		return InvokeResult{}, err
	}
	s.tasksMu.Lock()
	task := s.tasks[taskID]
	if task == nil {
		s.tasksMu.Unlock()
		return InvokeResult{}, fmt.Errorf("%w: task", ErrNotFound)
	}
	if index < 0 || index >= len(task.Steps) {
		s.tasksMu.Unlock()
		return InvokeResult{}, fmt.Errorf("%w: step index", ErrValidation)
	}
	step := &task.Steps[index]
	if step.Status != "pending" {
		status := step.Status
		s.tasksMu.Unlock()
		return InvokeResult{}, fmt.Errorf("%w: step is %s", ErrConflict, status)
	}
	step.Status = "running"
	grantID := task.GrantID
	userID := task.UserID
	tenantID := task.TenantID
	action := task.Steps[index].Action
	scopes := slices.Clone(task.Steps[index].Scopes)
	s.tasksMu.Unlock()

	key := "step:" + strconv.Itoa(index)
	ticket, err := s.store.Authorize(Check{
		GrantID:        grantID,
		UserID:         userID,
		TenantID:       tenantID,
		Action:         action,
		RequiredScopes: scopes,
		StepKey:        key,
	})
	if err != nil {
		status := "failed"
		revokeTask := false
		if errors.Is(err, ErrRevoked) {
			status = "blocked"
			revokeTask = true
		}
		s.finishTaskStep(taskID, index, status, revokeTask)
		s.audit("step_denied", grantID, userID, tenantID, action, err)
		return InvokeResult{}, err
	}
	credential, err := s.vault.Resolve(ticket.CredentialRef, userID, tenantID, action, ticket.Grant.Provider, scopes)
	if err != nil {
		s.store.FinishStep(grantID, key)
		s.finishTaskStep(taskID, index, "failed", false)
		s.audit("step_denied", grantID, userID, tenantID, action, err)
		return InvokeResult{}, err
	}
	result, err := s.execute(ctx, ExecutionRequest{
		GrantID:    grantID,
		UserID:     userID,
		TenantID:   tenantID,
		Action:     action,
		Provider:   ticket.Grant.Provider,
		Scopes:     scopes,
		Credential: credential,
	}, ticket.Revoked)
	if err != nil {
		s.store.FinishStep(grantID, key)
		s.finishTaskStep(taskID, index, "failed", false)
		return InvokeResult{}, err
	}
	s.store.FinishStep(grantID, key)
	s.finishTaskStep(taskID, index, "succeeded", false)
	return result, nil
}

// GetTask returns a copy of the running task state.
func (s *Service) GetTask(taskID string) (Task, error) {
	if err := ValidateID("task_id", taskID); err != nil {
		return Task{}, err
	}
	s.tasksMu.Lock()
	defer s.tasksMu.Unlock()
	task := s.tasks[taskID]
	if task == nil {
		return Task{}, fmt.Errorf("%w: task", ErrNotFound)
	}
	return cloneTask(task), nil
}

func (s *Service) finishTaskStep(taskID string, index int, status string, revokeTask bool) {
	s.tasksMu.Lock()
	defer s.tasksMu.Unlock()
	task := s.tasks[taskID]
	if task == nil || index < 0 || index >= len(task.Steps) {
		return
	}
	task.Steps[index].Status = status
	if revokeTask && task.RevokedAt == nil {
		now := nowUTC()
		task.RevokedAt = &now
	}
	allDone := true
	for _, step := range task.Steps {
		switch step.Status {
		case "succeeded", "failed", "blocked":
		default:
			allDone = false
		}
	}
	if allDone && task.FinishedAt == nil {
		now := time.Now().UTC().Truncate(time.Second)
		task.FinishedAt = &now
	}
}
