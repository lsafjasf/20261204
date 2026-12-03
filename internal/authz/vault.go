package authz

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// ExecutionCredential is created only after a successful pre-call check. The
// secret is tagged json:"-" so it cannot accidentally enter JSON model context.
type ExecutionCredential struct {
	Ref         string   `json:"ref"`
	Provider    string   `json:"provider"`
	Scopes      []string `json:"scopes"`
	Fingerprint string   `json:"fingerprint"`
	Secret      string   `json:"-"`
}

type storedCredential struct {
	ref         string
	userID      string
	tenantID    string
	action      string
	provider    string
	scopes      []string
	secret      string
	fingerprint string
}

// Vault keeps credential material in memory only. It is deliberately not
// serialized into state.json or returned by any HTTP response.
type Vault struct {
	mu      sync.RWMutex
	entries map[string]storedCredential
	secrets []string
}

// NewVault creates an empty in-memory credential vault.
func NewVault() *Vault {
	return &Vault{entries: make(map[string]storedCredential)}
}

// Put registers a credential for exactly one user, tenant, action, and
// provider. A credential cannot be shared across those dimensions.
func (v *Vault) Put(ref, userID, tenantID, action, provider string, scopes []string, secret string) error {
	if err := ValidateID("credential_ref", ref); err != nil {
		return err
	}
	if err := validateGrantDimensions(userID, tenantID, action, provider); err != nil {
		return err
	}
	normalized, err := normalizeScopes(scopes)
	if err != nil {
		return err
	}
	if len(normalized) == 0 {
		return fmt.Errorf("%w: credential needs at least one scope", ErrCredential)
	}
	if len(secret) < 8 || len(secret) > 4096 || strings.ContainsAny(secret, "\x00\r\n") {
		return fmt.Errorf("%w: invalid credential secret", ErrCredential)
	}
	sum := sha256.Sum256([]byte(secret))

	v.mu.Lock()
	defer v.mu.Unlock()
	if _, exists := v.entries[ref]; exists {
		return fmt.Errorf("%w: credential already exists", ErrConflict)
	}
	if existing, ok := v.findByTuple(userID, tenantID, action, provider); ok && existing.ref != ref {
		return fmt.Errorf("%w: tuple already has a credential", ErrConflict)
	}
	v.entries[ref] = storedCredential{
		ref:         ref,
		userID:      userID,
		tenantID:    tenantID,
		action:      action,
		provider:    provider,
		scopes:      normalized,
		secret:      secret,
		fingerprint: hex.EncodeToString(sum[:8]),
	}
	v.secrets = append(v.secrets, secret)
	slices.SortFunc(v.secrets, func(a, b string) int { return len(b) - len(a) })
	return nil
}

func (v *Vault) findByTuple(userID, tenantID, action, provider string) (storedCredential, bool) {
	for _, entry := range v.entries {
		if entry.userID == userID && entry.tenantID == tenantID &&
			entry.action == action && entry.provider == provider {
			return entry, true
		}
	}
	return storedCredential{}, false
}

// Resolve returns a credential only when every dimension and the required
// scopes match. Callers receive the secret for one execution and must never
// place it in a response or model context.
func (v *Vault) Resolve(ref, userID, tenantID, action, provider string, required []string) (ExecutionCredential, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	entry, ok := v.entries[ref]
	if !ok {
		return ExecutionCredential{}, fmt.Errorf("%w: credential not found", ErrCredential)
	}
	if entry.userID != userID || entry.tenantID != tenantID ||
		entry.action != action || entry.provider != provider {
		return ExecutionCredential{}, fmt.Errorf("%w: credential dimensions do not match", ErrCredential)
	}
	if !isSubset(required, entry.scopes) {
		return ExecutionCredential{}, fmt.Errorf("%w: credential lacks scopes: %s",
			ErrScope, strings.Join(missingScopes(required, entry.scopes), ","))
	}
	return ExecutionCredential{
		Ref:         entry.ref,
		Provider:    entry.provider,
		Scopes:      slices.Clone(entry.scopes),
		Fingerprint: entry.fingerprint,
		Secret:      entry.secret,
	}, nil
}

func (v *Vault) redact(text string) string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	for _, secret := range v.secrets {
		text = strings.ReplaceAll(text, secret, "[REDACTED]")
		encoded, _ := json.Marshal(secret)
		quoted := strings.Trim(string(encoded), `"`)
		if quoted != secret {
			text = strings.ReplaceAll(text, quoted, "[REDACTED]")
		}
		text = strings.ReplaceAll(text, base64.StdEncoding.EncodeToString([]byte(secret)), "[REDACTED]")
	}
	return text
}

// Redact removes registered secrets from free-form text before logging or
// returning an error message.
func (v *Vault) Redact(text string) string {
	return v.redact(text)
}

// SanitizeOutput redacts credential material from tool output before it is
// returned to the caller or model.
func (v *Vault) SanitizeOutput(output map[string]any) (map[string]any, error) {
	encoded, err := json.Marshal(output)
	if err != nil {
		return nil, fmt.Errorf("encode tool output: %w", err)
	}
	redacted := v.redact(string(encoded))
	var clean map[string]any
	if err := json.Unmarshal([]byte(redacted), &clean); err != nil {
		return nil, fmt.Errorf("decode sanitized tool output: %w", err)
	}
	return clean, nil
}
