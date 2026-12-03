package authz

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"sync"

	"authzservice/internal/leastprivilege"
)

// Service ties least-privilege policy, OAuth scopes, user grants, the
// credential vault, and the tool executor together.
type Service struct {
	store    *Store
	vault    *Vault
	policies *leastprivilege.Catalog
	executor Executor
	logger   *slog.Logger

	tasksMu sync.Mutex
	tasks   map[string]*Task
}

// NewService constructs an authorization service.
func NewService(store *Store, vault *Vault, policies *leastprivilege.Catalog, executor Executor, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &Service{
		store:    store,
		vault:    vault,
		policies: policies,
		executor: executor,
		logger:   logger,
		tasks:    make(map[string]*Task),
	}
}

// Store exposes the durable state for verification endpoints.
func (s *Service) Store() *Store {
	return s.store
}

// Vault exposes the vault for seeding and output sanitization.
func (s *Service) Vault() *Vault {
	return s.vault
}

// SuggestLeastPrivilege returns the local mock recommendation for an action.
func (s *Service) SuggestLeastPrivilege(action string) (leastprivilege.Suggestion, error) {
	if err := ValidateAction(action); err != nil {
		return leastprivilege.Suggestion{}, err
	}
	suggestion, ok := s.policies.Suggest(action)
	if !ok {
		return leastprivilege.Suggestion{}, fmt.Errorf("%w: unknown action %q", ErrForbidden, action)
	}
	return suggestion, nil
}

// Context returns credential-free grant metadata for model context.
func (s *Service) Context(userID, tenantID string) ([]SafeGrantView, error) {
	return s.store.SafeViews(userID, tenantID)
}

func validRequestedScopes(requested, minimal []string) error {
	if len(requested) == 0 {
		return nil
	}
	normalized, err := normalizeScopes(requested)
	if err != nil {
		return err
	}
	if !isSubset(normalized, minimal) {
		return fmt.Errorf("%w: requested scopes exceed least privilege: %s",
			ErrScope, strings.Join(missingScopes(normalized, minimal), ","))
	}
	return nil
}

// Invoke is the only path that resolves a credential. It performs the OAuth
// scope and user authorization checks immediately before execution.
func (s *Service) Invoke(ctx context.Context, req InvokeRequest) (InvokeResult, error) {
	if err := ValidateID("tenant_id", req.TenantID); err != nil {
		return InvokeResult{}, err
	}
	if err := ValidateID("user_id", req.UserID); err != nil {
		return InvokeResult{}, err
	}
	if err := ValidateAction(req.Action); err != nil {
		return InvokeResult{}, err
	}
	if err := ValidateID("grant_id", req.GrantID); err != nil {
		return InvokeResult{}, err
	}
	suggestion, err := s.SuggestLeastPrivilege(req.Action)
	if err != nil {
		s.audit("denied", req.GrantID, req.UserID, req.TenantID, req.Action, err)
		return InvokeResult{}, err
	}
	if err := validRequestedScopes(req.RequestedScopes, suggestion.Scopes); err != nil {
		s.audit("denied", req.GrantID, req.UserID, req.TenantID, req.Action, err)
		return InvokeResult{}, err
	}
	ticket, err := s.store.Authorize(Check{
		GrantID:        req.GrantID,
		UserID:         req.UserID,
		TenantID:       req.TenantID,
		Action:         req.Action,
		RequiredScopes: suggestion.Scopes,
	})
	if err != nil {
		s.audit("denied", req.GrantID, req.UserID, req.TenantID, req.Action, err)
		return InvokeResult{}, err
	}
	if ticket.Grant.Provider != suggestion.Provider {
		err := fmt.Errorf("%w: grant provider does not match local policy", ErrAuthorization)
		s.audit("denied", req.GrantID, req.UserID, req.TenantID, req.Action, err)
		return InvokeResult{}, err
	}
	credential, err := s.vault.Resolve(ticket.CredentialRef, req.UserID, req.TenantID, req.Action, suggestion.Provider, suggestion.Scopes)
	if err != nil {
		s.audit("denied", req.GrantID, req.UserID, req.TenantID, req.Action, err)
		return InvokeResult{}, err
	}
	return s.execute(ctx, ExecutionRequest{
		GrantID:    req.GrantID,
		UserID:     req.UserID,
		TenantID:   req.TenantID,
		Action:     req.Action,
		Provider:   suggestion.Provider,
		Scopes:     suggestion.Scopes,
		Credential: credential,
		Input:      req.Input,
	}, ticket.Revoked)
}

func (s *Service) execute(ctx context.Context, execReq ExecutionRequest, revokedBefore bool) (InvokeResult, error) {
	output, err := s.executor.Execute(ctx, execReq)
	if err != nil {
		s.audit("failed", execReq.GrantID, execReq.UserID, execReq.TenantID, execReq.Action, err)
		return InvokeResult{}, fmt.Errorf("tool execution failed: %s", s.vault.Redact(err.Error()))
	}
	clean, err := s.vault.SanitizeOutput(output)
	if err != nil {
		s.audit("failed", execReq.GrantID, execReq.UserID, execReq.TenantID, execReq.Action, err)
		return InvokeResult{}, err
	}
	revoked := revokedBefore
	if current, getErr := s.store.GetUserGrant(execReq.GrantID); getErr == nil && current.Status == StatusRevoked {
		revoked = true
	}
	s.audit("allowed", execReq.GrantID, execReq.UserID, execReq.TenantID, execReq.Action, nil)
	return InvokeResult{
		GrantID:           execReq.GrantID,
		Action:            execReq.Action,
		Output:            clean,
		Revoked:           revoked,
		AuthorizationPage: "/auth/authorize?grant_id=" + url.QueryEscape(execReq.GrantID),
		VerificationURL:   "/auth/verify?grant_id=" + url.QueryEscape(execReq.GrantID),
	}, nil
}

func (s *Service) audit(outcome, grantID, userID, tenantID, action string, err error) {
	attrs := []any{
		"outcome", outcome,
		"grant_id", grantID,
		"user_id", userID,
		"tenant_id", tenantID,
		"action", action,
	}
	if err != nil {
		attrs = append(attrs, "reason", s.vault.Redact(err.Error()))
	}
	s.logger.Info("tool_authorization", attrs...)
}

// Revoke immediately invalidates the user grant and OAuth scopes and persists
// the revocation record.
func (s *Service) Revoke(grantID, reason, actor string) (Revocation, error) {
	record, err := s.store.Revoke(grantID, reason, actor)
	if err != nil {
		s.audit("revocation_denied", grantID, "", "", "", err)
		return Revocation{}, err
	}
	s.audit("revoked", grantID, record.UserID, record.TenantID, record.Action, nil)
	return record, nil
}

// Verification returns the digest-backed consent snapshot for the auth page.
func (s *Service) Verification(grantID string) (VerificationRecord, string, error) {
	return s.store.Verification(grantID)
}

// Revocations exposes the persisted audit trail.
func (s *Service) Revocations() []Revocation {
	return s.store.Revocations()
}

func cloneTask(task *Task) Task {
	if task == nil {
		return Task{}
	}
	out := *task
	out.Steps = make([]TaskStep, len(task.Steps))
	for i, step := range task.Steps {
		step.Scopes = slices.Clone(step.Scopes)
		out.Steps[i] = step
	}
	out.RevokedAt = cloneTime(task.RevokedAt)
	out.FinishedAt = cloneTime(task.FinishedAt)
	return out
}
