package domain

import "time"

// SessionStatus is the lifecycle state of a working session. Once a handover
// package is sealed the source session becomes read-only forever.
type SessionStatus string

const (
	// SessionActive is the normal writable state of the source session.
	SessionActive SessionStatus = "active"
	// SessionReadOnly means the session has been handed over; every mutation
	// against it is rejected.
	SessionReadOnly SessionStatus = "read_only"
)

// ActorRole identifies which side of a handover a caller belongs to.
type ActorRole string

const (
	// RoleSource is the old/source session that owns the packaged data.
	RoleSource ActorRole = "source"
	// RoleReceiver is the new session that restores an allowed subset.
	RoleReceiver ActorRole = "receiver"
	// RoleOperator is a human operator driving the console.
	RoleOperator ActorRole = "operator"
)

// Principal identifies a caller through the X-Actor-Id / X-Actor-Role headers.
type Principal struct {
	Role ActorRole `json:"role"`
	ID   string    `json:"id"`
}

// Session is one working conversation. The source session hosts the goal,
// context, memories, checkpoints and permission snapshot that get packaged.
type Session struct {
	ID              string        `json:"id"`
	Title           string        `json:"title"`
	UID             string        `json:"uid,omitempty"`
	Status          SessionStatus `json:"status"`
	Model           string        `json:"model,omitempty"`
	HarnessVersion  string        `json:"harnessVersion,omitempty"`
	CreatedAt       time.Time     `json:"createdAt"`
	UpdatedAt       time.Time     `json:"updatedAt"`
	ReadOnlyAt      *time.Time    `json:"readOnlyAt,omitempty"`
	ReadOnlyPackage string        `json:"readOnlyPackageId,omitempty"`
	ReadOnlyReason  string        `json:"readOnlyReason,omitempty"`
	ParentPackageID string        `json:"parentPackageId,omitempty"`
	ReceiverOf      string        `json:"receiverOfPackageId,omitempty"`
}

// RestorePolicy is the allowlist policy attached to every packable record.
// The new session may only restore records whose policy is satisfied by the
// receiver's grants and the explicit re-confirmation.
type RestorePolicy struct {
	// Mode is one of:
	//   - "allow": open restore (default when empty);
	//   - "scope": restore only when the receiver holds RequiredScope;
	//   - "deny": explicitly quarantined and never restored.
	Mode string `json:"mode"`
	// RequiredScope is the grant the receiver must hold (e.g.
	// "memory.secret.read"). Empty means no extra scope is required.
	RequiredScope string `json:"requiredScope,omitempty"`
	// Sensitivity is one of public, internal or secret.
	Sensitivity string `json:"sensitivity,omitempty"`
	// Reason explains a deny/scope policy in Chinese for the handover page.
	Reason string `json:"reason,omitempty"`
}

// Goal is the task objective carried across the handover. Goals are persisted
// in goals.json.
type Goal struct {
	ID          string         `json:"id"`
	SessionID   string         `json:"sessionId"`
	Title       string         `json:"title"`
	Description string         `json:"description,omitempty"`
	Status      string         `json:"status"` // open | in_progress | completed
	Priority    string         `json:"priority,omitempty"`
	KeyResults  []string       `json:"keyResults,omitempty"`
	Policy      RestorePolicy  `json:"policy"`
	CreatedAt   time.Time      `json:"createdAt"`
	UpdatedAt   time.Time      `json:"updatedAt"`
	OriginID    string         `json:"originId,omitempty"`
	RestoredPkg string         `json:"restoredPackageId,omitempty"`
	Extra       map[string]any `json:"extra,omitempty"`
}

// ContextItem is a slice of working context (repo state, runbooks, notes).
// Context is persisted in contexts.json.
type ContextItem struct {
	ID        string        `json:"id"`
	SessionID string        `json:"sessionId"`
	Key       string        `json:"key"`
	Summary   string        `json:"summary"`
	Detail    string        `json:"detail,omitempty"`
	Source    string        `json:"source,omitempty"`
	Policy    RestorePolicy `json:"policy"`
	CreatedAt time.Time     `json:"createdAt"`
	UpdatedAt time.Time     `json:"updatedAt"`
	OriginID  string        `json:"originId,omitempty"`
}

// MemoryScope mirrors the three memory scopes used across the feedback suite.
type MemoryScope string

const (
	MemoryPreference  MemoryScope = "preference"
	MemoryTaskFact    MemoryScope = "task_fact"
	MemoryTempContext MemoryScope = "temp_context"
)

// Memory is a durable fact or preference. Memories are persisted in
// memories.json.
type Memory struct {
	ID        string        `json:"id"`
	SessionID string        `json:"sessionId"`
	Scope     MemoryScope   `json:"scope"`
	Key       string        `json:"key"`
	Value     string        `json:"value"`
	Policy    RestorePolicy `json:"policy"`
	CreatedAt time.Time     `json:"createdAt"`
	UpdatedAt time.Time     `json:"updatedAt"`
	OriginID  string        `json:"originId,omitempty"`
}

// Checkpoint is a recoverable progress marker. Checkpoints are persisted in
// checkpoints.json and let the receiver resume without redoing work.
type Checkpoint struct {
	ID        string        `json:"id"`
	SessionID string        `json:"sessionId"`
	Seq       int           `json:"seq"`
	Title     string        `json:"title"`
	Summary   string        `json:"summary"`
	Artifacts []string      `json:"artifacts,omitempty"`
	Policy    RestorePolicy `json:"policy"`
	CreatedAt time.Time     `json:"createdAt"`
	OriginID  string        `json:"originId,omitempty"`
}

// PermissionEntry is one grant in the source session's permission snapshot.
// Restored snapshots are copied as non-authoritative manifest records; they
// never confer live permissions on the receiver.
type PermissionEntry struct {
	ID                 string        `json:"id"`
	SessionID          string        `json:"sessionId"`
	Principal          string        `json:"principal"`
	Action             string        `json:"action"`
	Resource           string        `json:"resource"`
	Scope              string        `json:"scope"`
	Effect             string        `json:"effect"` // allow | deny
	ContainsCredential bool          `json:"containsCredential,omitempty"`
	CredentialRef      string        `json:"credentialRef,omitempty"`
	ExpiresAt          *time.Time    `json:"expiresAt,omitempty"`
	Policy             RestorePolicy `json:"policy"`
	CreatedAt          time.Time     `json:"createdAt"`
	OriginID           string        `json:"originId,omitempty"`
	ManifestOnly       bool          `json:"manifestOnly,omitempty"`
}

// PermissionSnapshot is the fifth packaged component: the complete permission
// state of the source session at handover time.
type PermissionSnapshot struct {
	TakenAt      time.Time         `json:"takenAt"`
	SourceID     string            `json:"sourceSessionId"`
	Entries      []PermissionEntry `json:"entries"`
	Fingerprint  string            `json:"fingerprint"`
	MockProvider string            `json:"mockProvider"`
}
