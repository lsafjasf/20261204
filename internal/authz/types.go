// Package authz implements per-user, per-tenant, per-action tool authorization
// with OAuth scope checks, immediate revocation, and task step gating.
package authz

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Sentinel errors returned by the service. Handlers map these to HTTP statuses.
var (
	ErrNotFound      = errors.New("not found")
	ErrValidation    = errors.New("validation failed")
	ErrConflict      = errors.New("conflict")
	ErrRevoked       = errors.New("authorization revoked")
	ErrScope         = errors.New("oauth scope check failed")
	ErrAuthorization = errors.New("user authorization check failed")
	ErrCredential    = errors.New("credential check failed")
	ErrForbidden     = errors.New("forbidden")
)

// Status is the lifecycle state of an OAuth grant or user grant.
type Status string

const (
	StatusActive  Status = "active"
	StatusRevoked Status = "revoked"
)

var (
	idPattern       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)
	actionPattern   = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)
	scopePattern    = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)
	providerPattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)
)

// ValidateID accepts opaque identifiers without whitespace or path separators.
func ValidateID(name, value string) error {
	if !idPattern.MatchString(value) {
		return fmt.Errorf("%w: invalid %s", ErrValidation, name)
	}
	return nil
}

// ValidateAction accepts lower-case dotted action names such as email.send.
func ValidateAction(value string) error {
	if !actionPattern.MatchString(value) {
		return fmt.Errorf("%w: invalid action", ErrValidation)
	}
	return nil
}

// ValidateScope accepts OAuth-style scope names such as mail.send.
func ValidateScope(value string) error {
	if !scopePattern.MatchString(value) {
		return fmt.Errorf("%w: invalid scope", ErrValidation)
	}
	return nil
}

// ValidateProvider accepts lower-case provider names.
func ValidateProvider(value string) error {
	if !providerPattern.MatchString(value) {
		return fmt.Errorf("%w: invalid provider", ErrValidation)
	}
	return nil
}

// UserGrant authorizes one action for one user in one tenant. It is the user
// authorization half of the pre-call check.
type UserGrant struct {
	ID            string     `json:"id"`
	UserID        string     `json:"user_id"`
	TenantID      string     `json:"tenant_id"`
	Action        string     `json:"action"`
	Provider      string     `json:"provider"`
	OAuthGrantID  string     `json:"oauth_grant_id"`
	Scopes        []string   `json:"scopes"`
	Status        Status     `json:"status"`
	CredentialRef string     `json:"credential_ref"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	RevokedAt     *time.Time `json:"revoked_at,omitempty"`
	RevocationID  string     `json:"revocation_id,omitempty"`
}

// OAuthGrant is the scope-bearing OAuth authorization. Its scopes are the
// upper bound for every tool call made under a linked UserGrant.
type OAuthGrant struct {
	ID           string     `json:"id"`
	UserID       string     `json:"user_id"`
	TenantID     string     `json:"tenant_id"`
	Provider     string     `json:"provider"`
	Scopes       []string   `json:"scopes"`
	Status       Status     `json:"status"`
	IssuedAt     time.Time  `json:"issued_at"`
	ExpiresAt    time.Time  `json:"expires_at"`
	RevokedAt    *time.Time `json:"revoked_at,omitempty"`
	RevocationID string     `json:"revocation_id,omitempty"`
}

// Revocation is an immutable audit record. It snapshots the OAuth scopes that
// were in force at revocation time and is persisted even after state reload.
type Revocation struct {
	ID           string    `json:"id"`
	GrantID      string    `json:"grant_id"`
	OAuthGrantID string    `json:"oauth_grant_id"`
	UserID       string    `json:"user_id"`
	TenantID     string    `json:"tenant_id"`
	Action       string    `json:"action"`
	Provider     string    `json:"provider"`
	Scopes       []string  `json:"scopes"`
	Reason       string    `json:"reason"`
	Actor        string    `json:"actor"`
	RevokedAt    time.Time `json:"revoked_at"`
}

// SafeGrantView is the only grant representation allowed in model context.
// It deliberately has no credential reference, token, or secret field.
type SafeGrantView struct {
	GrantID      string    `json:"grant_id"`
	UserID       string    `json:"user_id"`
	TenantID     string    `json:"tenant_id"`
	Action       string    `json:"action"`
	Provider     string    `json:"provider"`
	OAuthGrantID string    `json:"oauth_grant_id"`
	Scopes       []string  `json:"scopes"`
	OAuthScopes  []string  `json:"oauth_scopes"`
	Status       Status    `json:"status"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// InvokeRequest is what a model may send. It contains no secret material:
// the service resolves the credential internally from the grant.
type InvokeRequest struct {
	TenantID        string   `json:"tenant_id"`
	UserID          string   `json:"user_id"`
	Action          string   `json:"action"`
	GrantID         string   `json:"grant_id"`
	RequestedScopes []string `json:"requested_scopes,omitempty"`
	Input           any      `json:"input,omitempty"`
}

// InvokeResult is returned to the caller. Tool output is sanitized before it
// leaves the service.
type InvokeResult struct {
	GrantID           string         `json:"grant_id"`
	Action            string         `json:"action"`
	Output            map[string]any `json:"output"`
	Revoked           bool           `json:"revoked_during_call"`
	AuthorizationPage string         `json:"authorization_page"`
	VerificationURL   string         `json:"verification_url"`
}

// TaskStep is one pre-approved unit of work inside a task.
type TaskStep struct {
	Index  int      `json:"index"`
	Action string   `json:"action"`
	Scopes []string `json:"scopes,omitempty"`
	Status string   `json:"status"`
}

// Task is a running plan whose steps were approved before execution began.
type Task struct {
	ID         string     `json:"id"`
	GrantID    string     `json:"grant_id"`
	UserID     string     `json:"user_id"`
	TenantID   string     `json:"tenant_id"`
	Steps      []TaskStep `json:"steps"`
	CreatedAt  time.Time  `json:"created_at"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// VerificationRecord is a deterministic snapshot used by the authorization
// page. Anyone holding the JSON record can recompute the SHA-256 digest.
type VerificationRecord struct {
	Version        int      `json:"version"`
	GrantID        string   `json:"grant_id"`
	OAuthGrantID   string   `json:"oauth_grant_id"`
	UserID         string   `json:"user_id"`
	TenantID       string   `json:"tenant_id"`
	Action         string   `json:"action"`
	Provider       string   `json:"provider"`
	GrantScopes    []string `json:"grant_scopes"`
	OAuthScopes    []string `json:"oauth_scopes"`
	GrantStatus    Status   `json:"grant_status"`
	OAuthStatus    Status   `json:"oauth_status"`
	GrantRevokedAt string   `json:"grant_revoked_at,omitempty"`
	OAuthRevokedAt string   `json:"oauth_revoked_at,omitempty"`
	RevocationID   string   `json:"revocation_id,omitempty"`
	OAuthExpiresAt string   `json:"oauth_expires_at"`
}

// Digest returns the canonical SHA-256 digest of the verification record.
func (r VerificationRecord) Digest() string {
	encoded, err := json.Marshal(r)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func normalizeScopes(scopes []string) ([]string, error) {
	seen := make(map[string]struct{}, len(scopes))
	normalized := make([]string, 0, len(scopes))
	for _, scope := range scopes {
		scope = strings.TrimSpace(scope)
		if err := ValidateScope(scope); err != nil {
			return nil, err
		}
		if _, ok := seen[scope]; ok {
			continue
		}
		seen[scope] = struct{}{}
		normalized = append(normalized, scope)
	}
	slices.Sort(normalized)
	return normalized, nil
}

func scopeSet(scopes []string) map[string]struct{} {
	set := make(map[string]struct{}, len(scopes))
	for _, scope := range scopes {
		set[scope] = struct{}{}
	}
	return set
}

func isSubset(required, allowed []string) bool {
	allowedSet := scopeSet(allowed)
	for _, scope := range required {
		if _, ok := allowedSet[scope]; !ok {
			return false
		}
	}
	return true
}

func missingScopes(required, allowed []string) []string {
	allowedSet := scopeSet(allowed)
	var missing []string
	for _, scope := range required {
		if _, ok := allowedSet[scope]; !ok {
			missing = append(missing, scope)
		}
	}
	slices.Sort(missing)
	return missing
}

func nowUTC() time.Time {
	return time.Now().UTC().Truncate(time.Second)
}
