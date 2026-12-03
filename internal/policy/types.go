package policy

// MaskMode controls how a matched sensitive value is transformed.
type MaskMode string

const (
	// MaskRedact replaces the entire value with a fixed token.
	MaskRedact MaskMode = "redact"
	// MaskPartial keeps a small prefix/suffix visible and masks the middle.
	MaskPartial MaskMode = "partial"
	// MaskHash replaces the value with a SHA-256 hex digest.
	MaskHash MaskMode = "hash"
	// MaskBlock forbids the value: any match makes sanitization fail.
	MaskBlock MaskMode = "block"
)

// FieldRule is the per-field strategy applied to structured request fields.
type FieldRule struct {
	// FieldPath is the dot-separated path inside the request payload, e.g. "user.phone".
	FieldPath string `json:"fieldPath"`
	// Mode is the masking strategy for this field.
	Mode MaskMode `json:"mode"`
	// Required means the field must exist; a missing required field fails sanitization.
	Required bool `json:"required"`
	// AllowEmpty permits empty values even when Required is true.
	AllowEmpty bool `json:"allowEmpty"`
}

// ContentPattern scans free-form text (messages and model responses).
type ContentPattern struct {
	Name  string   `json:"name"`
	Regex string   `json:"regex"`
	Mode  MaskMode `json:"mode"`
}

// Policy is a sensitive-field strategy scoped to models and purposes.
type Policy struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
	// Models lists the model names this policy applies to. "*" matches any model.
	Models []string `json:"models"`
	// Purposes lists the invocation purposes, e.g. "general" or "medical". "*" matches any.
	Purposes []string `json:"purposes"`
	// Priority breaks ties when more than one policy matches; higher wins.
	Priority int              `json:"priority"`
	Fields   []FieldRule      `json:"fields"`
	Patterns []ContentPattern `json:"patterns"`
	// UpdatedAt is an RFC3339 timestamp recording the last strategy upgrade.
	UpdatedAt string `json:"updatedAt"`
}

// Snapshot captures the exact strategy used for one invocation.
type Snapshot struct {
	PolicyID  string `json:"policyId"`
	Version   int    `json:"version"`
	UpdatedAt string `json:"updatedAt"`
}

// SnapshotOf returns an immutable snapshot of a policy.
func (p Policy) SnapshotOf() Snapshot {
	return Snapshot{PolicyID: p.ID, Version: p.Version, UpdatedAt: p.UpdatedAt}
}
