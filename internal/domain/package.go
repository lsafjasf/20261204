package domain

import "time"

// PackageStatus is the lifecycle of a handover package.
type PackageStatus string

const (
	// PackageDraft is assembled but not sealed; the source stays writable.
	PackageDraft PackageStatus = "draft"
	// PackageSealed is frozen and handed over; the source session is read-only
	// and the receiver may inspect the page and re-confirm.
	PackageSealed PackageStatus = "sealed"
	// PackageConfirmed means the receiver explicitly re-confirmed, including
	// any required version-difference acknowledgment.
	PackageConfirmed PackageStatus = "confirmed"
	// PackageRestored means the allowed subset was materialized in a new
	// receiver session.
	PackageRestored PackageStatus = "restored"
)

// DecisionRule explains why one packaged item is allowed or denied.
type DecisionRule string

const (
	RuleExplicitAllow DecisionRule = "explicit_allow"
	RuleDefaultAllow  DecisionRule = "default_allow"
	RuleMissingScope  DecisionRule = "missing_required_scope"
	RuleExplicitDeny  DecisionRule = "explicitly_not_restorable"
	RuleCredential    DecisionRule = "credential_material_excluded"
	RuleSnapshotAllow DecisionRule = "snapshot_manifest_allowed"
)

// RestoreDecision is the per-item allowlist verdict computed while assembling
// a package and re-evaluated at restore time.
type RestoreDecision struct {
	ItemKind      string       `json:"itemKind"` // goal|context|memory|checkpoint|permission
	ItemID        string       `json:"itemId"`
	Title         string       `json:"title"`
	Allowed       bool         `json:"allowed"`
	Rule          DecisionRule `json:"rule"`
	Reason        string       `json:"reason"`
	RequiredScope string       `json:"requiredScope,omitempty"`
	Sensitivity   string       `json:"sensitivity,omitempty"`
	DecidedAt     time.Time    `json:"decidedAt"`
}

// HandoverBundle is the five-component payload packaged for cross-session
// handover: goal, context, memory, checkpoints and permission snapshot.
type HandoverBundle struct {
	Goals              []Goal             `json:"goals"`
	Context            []ContextItem      `json:"context"`
	Memories           []Memory           `json:"memories"`
	Checkpoints        []Checkpoint       `json:"checkpoints"`
	PermissionSnapshot PermissionSnapshot `json:"permissionSnapshot"`
}

// Counts returns the number of records in each bundle section.
func (b HandoverBundle) Counts() map[string]int {
	return map[string]int{
		"goals":              len(b.Goals),
		"context":            len(b.Context),
		"memories":           len(b.Memories),
		"checkpoints":        len(b.Checkpoints),
		"permissions":        len(b.PermissionSnapshot.Entries),
		"permissionSnapshot": 1,
	}
}

// HandoverPackage is the sealed (or draft) cross-session handover aggregate.
type HandoverPackage struct {
	ID                 string            `json:"id"`
	SessionID          string            `json:"sessionId"`
	Seq                int               `json:"seq"`
	Title              string            `json:"title"`
	Status             PackageStatus     `json:"status"`
	CreatedAt          time.Time         `json:"createdAt"`
	SealedAt           *time.Time        `json:"sealedAt,omitempty"`
	RestoredAt         *time.Time        `json:"restoredAt,omitempty"`
	SealedBy           *Principal        `json:"sealedBy,omitempty"`
	Bundle             HandoverBundle    `json:"bundle"`
	Decisions          []RestoreDecision `json:"decisions"`
	ContentHash        string            `json:"contentHash,omitempty"`
	VersionBaseline    EnvironmentRef    `json:"versionBaseline"`
	VersionFingerprint string            `json:"versionFingerprint,omitempty"`
	ConfirmationID     string            `json:"confirmationId,omitempty"`
	RestoreID          string            `json:"restoreId,omitempty"`
	Note               string            `json:"note,omitempty"`
}

// EnvironmentRef is the minimal model/tool version coordinate set recorded at
// handover time. The full diff report is produced by the local mock provider.
type EnvironmentRef struct {
	ProfileID  string              `json:"profileId"`
	Label      string              `json:"label"`
	Model      VersionCoordinate   `json:"model"`
	Tools      []VersionCoordinate `json:"tools"`
	CapturedAt time.Time           `json:"capturedAt"`
	Source     string              `json:"source"`
}

// Confirmation is the receiver's explicit re-confirmation record.
type Confirmation struct {
	ID                     string    `json:"id"`
	PackageID              string    `json:"packageId"`
	ReceiverID             string    `json:"receiverId"`
	Actor                  Principal `json:"actor"`
	Acknowledge            bool      `json:"acknowledge"`
	AckVersionChanges      bool      `json:"acknowledgeVersionChanges"`
	VersionFingerprint     string    `json:"versionFingerprint"`
	ChangedCoordinateCount int       `json:"changedCoordinateCount"`
	Note                   string    `json:"note,omitempty"`
	ConfirmedAt            time.Time `json:"confirmedAt"`
}

// RestoredRef counts the records materialized into each JSON collection.
type RestoredRef struct {
	Collection string `json:"collection"`
	File       string `json:"file"`
	Count      int    `json:"count"`
}

// RestoreReport is the auditable outcome of restoring an allowed subset.
type RestoreReport struct {
	ID                  string            `json:"id"`
	PackageID           string            `json:"packageId"`
	ReceiverSessionID   string            `json:"receiverSessionId"`
	ReceiverID          string            `json:"receiverId"`
	ConfirmedAt         time.Time         `json:"confirmedAt"`
	RestoredAt          time.Time         `json:"restoredAt"`
	VersionFingerprint  string            `json:"versionFingerprint"`
	TotalItems          int               `json:"totalItems"`
	AllowedCount        int               `json:"allowedCount"`
	DeniedCount         int               `json:"deniedCount"`
	Decisions           []RestoreDecision `json:"decisions"`
	RestoredCollections []RestoredRef     `json:"restoredCollections"`
	DeniedItemIDs       []string          `json:"deniedItemIds"`
	Message             string            `json:"message"`
}

// AuditEvent is one append-only diagnostic record.
type AuditEvent struct {
	ID        string         `json:"id"`
	At        time.Time      `json:"at"`
	Kind      string         `json:"kind"` // package.created|package.sealed|session.readonly|confirm|restore|readonly_blocked|version_check|export
	PackageID string         `json:"packageId,omitempty"`
	SessionID string         `json:"sessionId,omitempty"`
	Actor     *Principal     `json:"actor,omitempty"`
	Message   string         `json:"message"`
	Details   map[string]any `json:"details,omitempty"`
}
