package authz

import (
	"context"
	"fmt"
)

// ExecutionRequest is handed to a tool adapter after all authorization checks
// pass. Secret is available only here and is tagged out of JSON serialization.
type ExecutionRequest struct {
	GrantID    string
	UserID     string
	TenantID   string
	Action     string
	Provider   string
	Scopes     []string
	Credential ExecutionCredential
	Input      any
}

// Executor performs the actual tool action. Implementations must not return
// credential material in their output; the service sanitizes output anyway.
type Executor interface {
	Execute(ctx context.Context, req ExecutionRequest) (map[string]any, error)
}

// MockExecutor is a local adapter used by the demo and tests. It never echoes
// the secret.
type MockExecutor struct{}

// Execute returns a deterministic, credential-free result.
func (MockExecutor) Execute(ctx context.Context, req ExecutionRequest) (map[string]any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if req.Credential.Secret == "" {
		return nil, fmt.Errorf("%w: executor received no credential", ErrCredential)
	}
	return map[string]any{
		"status":                 "completed",
		"provider":               req.Provider,
		"action":                 req.Action,
		"credential_fingerprint": req.Credential.Fingerprint,
		"scopes_used":            req.Scopes,
	}, nil
}
