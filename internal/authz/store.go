package authz

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const stateVersion = 1

type persistedState struct {
	Version     int          `json:"version"`
	OAuthGrants []OAuthGrant `json:"oauth_grants"`
	UserGrants  []UserGrant  `json:"user_grants"`
	Revocations []Revocation `json:"revocations"`
	SavedAt     time.Time    `json:"saved_at"`
}

// Store owns all authorization state. A single mutex linearizes revocation
// against authorization checks, which is what makes revocation immediate for
// calls that have not started yet.
type Store struct {
	mu        sync.Mutex
	dir       string
	statePath string
	state     persistedState
	// startedSteps records steps that entered execution before a revocation.
	// Such steps may finish; steps not present here are new calls and are blocked.
	startedSteps map[string]time.Time
}

// NewStore loads (or initializes) the JSON state under dir. An empty dir keeps
// the store in memory, which is useful for tests but not for production use.
func NewStore(dir string) (*Store, error) {
	store := &Store{
		dir:          dir,
		statePath:    filepath.Join(dir, "state.json"),
		startedSteps: make(map[string]time.Time),
		state: persistedState{
			Version: stateVersion,
			SavedAt: nowUTC(),
		},
	}
	if dir == "" {
		return store, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create state dir: %w", err)
	}
	data, err := os.ReadFile(store.statePath)
	if errors.Is(err, os.ErrNotExist) {
		if err := store.save(store.state); err != nil {
			return nil, err
		}
		return store, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read state: %w", err)
	}
	if err := json.Unmarshal(data, &store.state); err != nil {
		return nil, fmt.Errorf("decode state: %w", err)
	}
	if store.state.Version != stateVersion {
		return nil, fmt.Errorf("unsupported state version %d", store.state.Version)
	}
	return store, nil
}

// StatePath is where OAuth scopes, user grants, and revocations are persisted.
func (s *Store) StatePath() string {
	return s.statePath
}

func (s *Store) save(state persistedState) error {
	if s.dir == "" {
		return nil
	}
	state.Version = stateVersion
	state.SavedAt = nowUTC()
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode state: %w", err)
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(s.dir, ".state-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp state: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("secure temp state: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write temp state: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync temp state: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp state: %w", err)
	}
	if err := os.Rename(tmpName, s.statePath); err != nil {
		return fmt.Errorf("replace state: %w", err)
	}
	return nil
}

func cloneState(in persistedState) persistedState {
	out := persistedState{
		Version:     in.Version,
		SavedAt:     in.SavedAt,
		OAuthGrants: make([]OAuthGrant, len(in.OAuthGrants)),
		UserGrants:  make([]UserGrant, len(in.UserGrants)),
		Revocations: make([]Revocation, len(in.Revocations)),
	}
	for i, grant := range in.OAuthGrants {
		grant.Scopes = slices.Clone(grant.Scopes)
		grant.RevokedAt = cloneTime(grant.RevokedAt)
		out.OAuthGrants[i] = grant
	}
	for i, grant := range in.UserGrants {
		grant.Scopes = slices.Clone(grant.Scopes)
		grant.RevokedAt = cloneTime(grant.RevokedAt)
		out.UserGrants[i] = grant
	}
	for i, revocation := range in.Revocations {
		revocation.Scopes = slices.Clone(revocation.Scopes)
		out.Revocations[i] = revocation
	}
	return out
}

func cloneTime(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	value := *t
	return &value
}

func (s *Store) commit(mutate func(*persistedState) error) error {
	candidate := cloneState(s.state)
	if err := mutate(&candidate); err != nil {
		return err
	}
	if err := s.save(candidate); err != nil {
		return err
	}
	s.state = candidate
	return nil
}

func newID(prefix string) (string, error) {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate id: %w", err)
	}
	return prefix + hex.EncodeToString(buf), nil
}

func findOAuth(state *persistedState, id string) *OAuthGrant {
	for i := range state.OAuthGrants {
		if state.OAuthGrants[i].ID == id {
			return &state.OAuthGrants[i]
		}
	}
	return nil
}

func findUserGrant(state *persistedState, id string) *UserGrant {
	for i := range state.UserGrants {
		if state.UserGrants[i].ID == id {
			return &state.UserGrants[i]
		}
	}
	return nil
}

func copyOAuthGrant(grant *OAuthGrant) OAuthGrant {
	if grant == nil {
		return OAuthGrant{}
	}
	out := *grant
	out.Scopes = slices.Clone(grant.Scopes)
	out.RevokedAt = cloneTime(grant.RevokedAt)
	return out
}

func copyUserGrant(grant *UserGrant) UserGrant {
	if grant == nil {
		return UserGrant{}
	}
	out := *grant
	out.Scopes = slices.Clone(grant.Scopes)
	out.RevokedAt = cloneTime(grant.RevokedAt)
	return out
}

func validateGrantDimensions(userID, tenantID, action, provider string) error {
	if err := ValidateID("user_id", userID); err != nil {
		return err
	}
	if err := ValidateID("tenant_id", tenantID); err != nil {
		return err
	}
	if err := ValidateAction(action); err != nil {
		return err
	}
	return ValidateProvider(provider)
}

func stepKey(grantID, step string) string {
	return grantID + "|" + step
}

func uniqueUserGrants(state *persistedState, userID, tenantID string) []UserGrant {
	grants := make([]UserGrant, 0, len(state.UserGrants))
	for _, grant := range state.UserGrants {
		if grant.UserID == userID && grant.TenantID == tenantID {
			copy := grant
			copy.Scopes = slices.Clone(grant.Scopes)
			copy.RevokedAt = cloneTime(grant.RevokedAt)
			grants = append(grants, copy)
		}
	}
	slices.SortFunc(grants, func(a, b UserGrant) int {
		return strings.Compare(a.Action, b.Action)
	})
	return grants
}

// AddOAuthGrant records the OAuth scopes issued for a user, tenant, and
// provider. It is the scope ceiling used by every later tool call.
func (s *Store) AddOAuthGrant(grant OAuthGrant) (OAuthGrant, error) {
	if err := ValidateID("oauth_grant_id", grant.ID); err != nil {
		return OAuthGrant{}, err
	}
	if err := validateGrantDimensions(grant.UserID, grant.TenantID, "oauth.issue", grant.Provider); err != nil {
		return OAuthGrant{}, err
	}
	scopes, err := normalizeScopes(grant.Scopes)
	if err != nil {
		return OAuthGrant{}, err
	}
	if len(scopes) == 0 {
		return OAuthGrant{}, fmt.Errorf("%w: at least one oauth scope is required", ErrValidation)
	}
	now := nowUTC()
	if grant.IssuedAt.IsZero() {
		grant.IssuedAt = now
	}
	if grant.ExpiresAt.IsZero() {
		grant.ExpiresAt = now.Add(24 * time.Hour)
	}
	if !grant.ExpiresAt.After(grant.IssuedAt) {
		return OAuthGrant{}, fmt.Errorf("%w: oauth expiry must be after issue time", ErrValidation)
	}
	grant.Scopes = scopes
	grant.Status = StatusActive
	grant.RevokedAt = nil
	grant.RevocationID = ""

	s.mu.Lock()
	defer s.mu.Unlock()
	if findOAuth(&s.state, grant.ID) != nil {
		return OAuthGrant{}, fmt.Errorf("%w: oauth grant already exists", ErrConflict)
	}
	err = s.commit(func(state *persistedState) error {
		state.OAuthGrants = append(state.OAuthGrants, grant)
		return nil
	})
	if err != nil {
		return OAuthGrant{}, err
	}
	return copyOAuthGrant(&grant), nil
}

// AddUserGrant records explicit user authorization for one action. Scopes on
// the grant must be a subset of the linked OAuth grant.
func (s *Store) AddUserGrant(grant UserGrant) (UserGrant, error) {
	if err := ValidateID("grant_id", grant.ID); err != nil {
		return UserGrant{}, err
	}
	if err := validateGrantDimensions(grant.UserID, grant.TenantID, grant.Action, grant.Provider); err != nil {
		return UserGrant{}, err
	}
	if err := ValidateID("credential_ref", grant.CredentialRef); err != nil {
		return UserGrant{}, err
	}
	scopes, err := normalizeScopes(grant.Scopes)
	if err != nil {
		return UserGrant{}, err
	}
	now := nowUTC()
	grant.CreatedAt = now
	grant.UpdatedAt = now
	grant.Status = StatusActive
	grant.RevokedAt = nil
	grant.RevocationID = ""
	grant.Scopes = scopes

	s.mu.Lock()
	defer s.mu.Unlock()
	if findUserGrant(&s.state, grant.ID) != nil {
		return UserGrant{}, fmt.Errorf("%w: user grant already exists", ErrConflict)
	}
	oauth := findOAuth(&s.state, grant.OAuthGrantID)
	if oauth == nil {
		return UserGrant{}, fmt.Errorf("%w: linked oauth grant not found", ErrNotFound)
	}
	if oauth.Status != StatusActive {
		return UserGrant{}, fmt.Errorf("%w: linked oauth grant is not active", ErrRevoked)
	}
	if oauth.UserID != grant.UserID || oauth.TenantID != grant.TenantID || oauth.Provider != grant.Provider {
		return UserGrant{}, fmt.Errorf("%w: oauth grant dimensions do not match", ErrAuthorization)
	}
	if !isSubset(scopes, oauth.Scopes) {
		return UserGrant{}, fmt.Errorf("%w: grant scopes exceed oauth scopes: %s",
			ErrScope, strings.Join(missingScopes(scopes, oauth.Scopes), ","))
	}
	err = s.commit(func(state *persistedState) error {
		state.UserGrants = append(state.UserGrants, grant)
		return nil
	})
	if err != nil {
		return UserGrant{}, err
	}
	return copyUserGrant(&grant), nil
}

func (s *Store) approveScopes(state *persistedState, grant *UserGrant, check Check) error {
	oauth := findOAuth(state, grant.OAuthGrantID)
	if oauth == nil {
		return fmt.Errorf("%w: linked oauth grant missing", ErrAuthorization)
	}
	if oauth.UserID != grant.UserID || oauth.TenantID != grant.TenantID || oauth.Provider != grant.Provider {
		return fmt.Errorf("%w: oauth grant dimensions do not match", ErrAuthorization)
	}
	if nowUTC().After(oauth.ExpiresAt) {
		return fmt.Errorf("%w: oauth grant expired at %s", ErrScope, oauth.ExpiresAt.Format(time.RFC3339))
	}
	for _, scope := range check.RequiredScopes {
		if err := ValidateScope(scope); err != nil {
			return err
		}
	}
	if !isSubset(check.RequiredScopes, grant.Scopes) {
		return fmt.Errorf("%w: missing user-grant scopes: %s",
			ErrScope, strings.Join(missingScopes(check.RequiredScopes, grant.Scopes), ","))
	}
	if !isSubset(check.RequiredScopes, oauth.Scopes) {
		return fmt.Errorf("%w: missing oauth scopes: %s",
			ErrScope, strings.Join(missingScopes(check.RequiredScopes, oauth.Scopes), ","))
	}
	return nil
}

func validateCheck(check Check) error {
	if err := ValidateID("grant_id", check.GrantID); err != nil {
		return err
	}
	if err := ValidateID("user_id", check.UserID); err != nil {
		return err
	}
	if err := ValidateID("tenant_id", check.TenantID); err != nil {
		return err
	}
	if err := ValidateAction(check.Action); err != nil {
		return err
	}
	if check.StepKey != "" {
		if len(check.StepKey) > 128 || strings.ContainsAny(check.StepKey, "\x00\r\n") {
			return fmt.Errorf("%w: invalid step key", ErrValidation)
		}
	}
	return nil
}

// Check describes one pre-call authorization check. StepKey is set for
// pre-approved task steps; an empty StepKey means a standalone tool call.
type Check struct {
	GrantID        string
	UserID         string
	TenantID       string
	Action         string
	RequiredScopes []string
	StepKey        string
}

// Ticket is returned only after the grant and OAuth scope check pass under the
// store lock. The caller may execute the tool using CredentialRef, but the
// reference never leaves the service boundary.
type Ticket struct {
	Grant          UserGrant
	OAuthScopes    []string
	CredentialRef  string
	Revoked        bool
	AlreadyStarted bool
	StartedAt      time.Time
}

// Authorize performs the atomic pre-call check. A revoked grant rejects every
// call that has not already entered execution. If a step is already recorded as
// started, it may finish (Revoked is true on the ticket) but no later step can
// start.
func (s *Store) Authorize(check Check) (Ticket, error) {
	if err := validateCheck(check); err != nil {
		return Ticket{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	grant := findUserGrant(&s.state, check.GrantID)
	if grant == nil {
		return Ticket{}, fmt.Errorf("%w: user grant", ErrNotFound)
	}
	if grant.UserID != check.UserID || grant.TenantID != check.TenantID || grant.Action != check.Action {
		return Ticket{}, fmt.Errorf("%w: grant does not match user, tenant, or action", ErrAuthorization)
	}

	var startedAt time.Time
	alreadyStarted := false
	if check.StepKey != "" {
		key := stepKey(check.GrantID, check.StepKey)
		if value, ok := s.startedSteps[key]; ok {
			startedAt = value
			alreadyStarted = true
		}
	}
	if grant.Status == StatusRevoked {
		if alreadyStarted {
			return s.ticketFor(grant, startedAt, true, true)
		}
		return Ticket{}, fmt.Errorf("%w: user grant revoked at %s",
			ErrRevoked, formatOptionalTime(grant.RevokedAt))
	}
	oauth := findOAuth(&s.state, grant.OAuthGrantID)
	if oauth == nil {
		return Ticket{}, fmt.Errorf("%w: linked oauth grant missing", ErrAuthorization)
	}
	if oauth.Status == StatusRevoked {
		if alreadyStarted {
			return s.ticketFor(grant, startedAt, true, true)
		}
		return Ticket{}, fmt.Errorf("%w: oauth grant revoked at %s",
			ErrRevoked, formatOptionalTime(oauth.RevokedAt))
	}
	if err := s.approveScopes(&s.state, grant, check); err != nil {
		return Ticket{}, err
	}
	if check.StepKey != "" && !alreadyStarted {
		startedAt = nowUTC()
		s.startedSteps[stepKey(check.GrantID, check.StepKey)] = startedAt
	}
	return s.ticketFor(grant, startedAt, false, alreadyStarted)
}

func (s *Store) ticketFor(grant *UserGrant, startedAt time.Time, revoked, alreadyStarted bool) (Ticket, error) {
	oauth := findOAuth(&s.state, grant.OAuthGrantID)
	if oauth == nil {
		return Ticket{}, fmt.Errorf("%w: linked oauth grant missing", ErrAuthorization)
	}
	return Ticket{
		Grant:          copyUserGrant(grant),
		OAuthScopes:    slices.Clone(oauth.Scopes),
		CredentialRef:  grant.CredentialRef,
		Revoked:        revoked,
		AlreadyStarted: alreadyStarted,
		StartedAt:      startedAt,
	}, nil
}

func formatOptionalTime(value *time.Time) string {
	if value == nil {
		return "unknown"
	}
	return value.Format(time.RFC3339)
}

// FinishStep removes a task step from the started set. Completed steps no
// longer need the in-flight allowance, and failed steps cannot be retried after
// a revocation.
func (s *Store) FinishStep(grantID, step string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := stepKey(grantID, step)
	delete(s.startedSteps, key)
}

// GetUserGrant returns a copy for read-only presentation.
func (s *Store) GetUserGrant(id string) (UserGrant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	grant := findUserGrant(&s.state, id)
	if grant == nil {
		return UserGrant{}, fmt.Errorf("%w: user grant", ErrNotFound)
	}
	return copyUserGrant(grant), nil
}

// GetOAuthGrant returns a copy for read-only presentation.
func (s *Store) GetOAuthGrant(id string) (OAuthGrant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	grant := findOAuth(&s.state, id)
	if grant == nil {
		return OAuthGrant{}, fmt.Errorf("%w: oauth grant", ErrNotFound)
	}
	return copyOAuthGrant(grant), nil
}

func validText(name, value string, max int) error {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > max || strings.ContainsAny(value, "\x00\r\n") {
		return fmt.Errorf("%w: invalid %s", ErrValidation, name)
	}
	return nil
}

// Revoke atomically revokes the user grant and its linked OAuth grant. The
// revocation record snapshots OAuth scopes for later audit and is written to
// state.json before the call returns. The operation is idempotent.
func (s *Store) Revoke(grantID, reason, actor string) (Revocation, error) {
	if err := ValidateID("grant_id", grantID); err != nil {
		return Revocation{}, err
	}
	if err := validText("reason", reason, 200); err != nil {
		return Revocation{}, err
	}
	if err := validText("actor", actor, 128); err != nil {
		return Revocation{}, err
	}
	reason = strings.TrimSpace(reason)
	actor = strings.TrimSpace(actor)

	s.mu.Lock()
	defer s.mu.Unlock()
	grant := findUserGrant(&s.state, grantID)
	if grant == nil {
		return Revocation{}, fmt.Errorf("%w: user grant", ErrNotFound)
	}
	oauth := findOAuth(&s.state, grant.OAuthGrantID)
	if oauth == nil {
		return Revocation{}, fmt.Errorf("%w: linked oauth grant missing", ErrAuthorization)
	}
	if grant.Status == StatusRevoked && oauth.Status == StatusRevoked {
		for i := len(s.state.Revocations) - 1; i >= 0; i-- {
			record := s.state.Revocations[i]
			if record.GrantID == grantID || record.OAuthGrantID == oauth.ID {
				record.Scopes = slices.Clone(record.Scopes)
				return record, nil
			}
		}
		return Revocation{}, fmt.Errorf("%w: revocation record missing", ErrNotFound)
	}
	revocationID, err := newID("rev_")
	if err != nil {
		return Revocation{}, err
	}
	now := nowUTC()
	record := Revocation{
		ID:           revocationID,
		GrantID:      grant.ID,
		OAuthGrantID: oauth.ID,
		UserID:       grant.UserID,
		TenantID:     grant.TenantID,
		Action:       grant.Action,
		Provider:     grant.Provider,
		Scopes:       slices.Clone(oauth.Scopes),
		Reason:       reason,
		Actor:        actor,
		RevokedAt:    now,
	}
	err = s.commit(func(state *persistedState) error {
		stateGrant := findUserGrant(state, grantID)
		stateOAuth := findOAuth(state, grant.OAuthGrantID)
		if stateGrant == nil || stateOAuth == nil {
			return fmt.Errorf("%w: grant disappeared during revocation", ErrConflict)
		}
		stateGrant.Status = StatusRevoked
		stateGrant.RevokedAt = cloneTime(&now)
		stateGrant.UpdatedAt = now
		stateGrant.RevocationID = revocationID
		stateOAuth.Status = StatusRevoked
		stateOAuth.RevokedAt = cloneTime(&now)
		stateOAuth.RevocationID = revocationID
		state.Revocations = append(state.Revocations, record)
		return nil
	})
	if err != nil {
		return Revocation{}, err
	}
	return record, nil
}

// Revocations returns a copy of the durable revocation audit log.
func (s *Store) Revocations() []Revocation {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Revocation, len(s.state.Revocations))
	for i, record := range s.state.Revocations {
		record.Scopes = slices.Clone(record.Scopes)
		out[i] = record
	}
	return out
}

// Verification returns the deterministic consent record and its SHA-256 digest.
func (s *Store) Verification(grantID string) (VerificationRecord, string, error) {
	if err := ValidateID("grant_id", grantID); err != nil {
		return VerificationRecord{}, "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	grant := findUserGrant(&s.state, grantID)
	if grant == nil {
		return VerificationRecord{}, "", fmt.Errorf("%w: user grant", ErrNotFound)
	}
	oauth := findOAuth(&s.state, grant.OAuthGrantID)
	if oauth == nil {
		return VerificationRecord{}, "", fmt.Errorf("%w: linked oauth grant missing", ErrAuthorization)
	}
	record := VerificationRecord{
		Version:        stateVersion,
		GrantID:        grant.ID,
		OAuthGrantID:   oauth.ID,
		UserID:         grant.UserID,
		TenantID:       grant.TenantID,
		Action:         grant.Action,
		Provider:       grant.Provider,
		GrantScopes:    slices.Clone(grant.Scopes),
		OAuthScopes:    slices.Clone(oauth.Scopes),
		GrantStatus:    grant.Status,
		OAuthStatus:    oauth.Status,
		GrantRevokedAt: optionalTimeString(grant.RevokedAt),
		OAuthRevokedAt: optionalTimeString(oauth.RevokedAt),
		RevocationID:   firstNonEmpty(grant.RevocationID, oauth.RevocationID),
		OAuthExpiresAt: oauth.ExpiresAt.UTC().Format(time.RFC3339),
	}
	return record, record.Digest(), nil
}

func optionalTimeString(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// SafeViews returns grant summaries that are safe to place in model context.
// Credential references and secrets are intentionally omitted.
func (s *Store) SafeViews(userID, tenantID string) ([]SafeGrantView, error) {
	if err := ValidateID("user_id", userID); err != nil {
		return nil, err
	}
	if err := ValidateID("tenant_id", tenantID); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	grants := uniqueUserGrants(&s.state, userID, tenantID)
	views := make([]SafeGrantView, 0, len(grants))
	for _, grant := range grants {
		oauth := findOAuth(&s.state, grant.OAuthGrantID)
		if oauth == nil {
			continue
		}
		status := grant.Status
		if oauth.Status == StatusRevoked {
			status = StatusRevoked
		}
		views = append(views, SafeGrantView{
			GrantID:      grant.ID,
			UserID:       grant.UserID,
			TenantID:     grant.TenantID,
			Action:       grant.Action,
			Provider:     grant.Provider,
			OAuthGrantID: grant.OAuthGrantID,
			Scopes:       slices.Clone(grant.Scopes),
			OAuthScopes:  slices.Clone(oauth.Scopes),
			Status:       status,
			ExpiresAt:    oauth.ExpiresAt,
		})
	}
	return views, nil
}

// HasActiveGrant reports whether the grant and its OAuth grant are both live.
// It is intended for task admission, not as the per-step check.
func (s *Store) HasActiveGrant(grantID, userID, tenantID, action string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	grant := findUserGrant(&s.state, grantID)
	if grant == nil {
		return fmt.Errorf("%w: user grant", ErrNotFound)
	}
	if grant.UserID != userID || grant.TenantID != tenantID || grant.Action != action {
		return fmt.Errorf("%w: grant dimensions do not match", ErrAuthorization)
	}
	if grant.Status == StatusRevoked {
		return fmt.Errorf("%w: user grant", ErrRevoked)
	}
	oauth := findOAuth(&s.state, grant.OAuthGrantID)
	if oauth == nil {
		return fmt.Errorf("%w: linked oauth grant missing", ErrAuthorization)
	}
	if oauth.Status == StatusRevoked {
		return fmt.Errorf("%w: oauth grant", ErrRevoked)
	}
	if nowUTC().After(oauth.ExpiresAt) {
		return fmt.Errorf("%w: oauth grant expired", ErrScope)
	}
	return nil
}
