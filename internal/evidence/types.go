package evidence

import "time"

// Stance is how a piece of evidence relates to a conclusion.
type Stance string

const (
	StanceSupport Stance = "support"
	StanceAgainst Stance = "against"
	StanceUnknown Stance = "unknown"
)

// Confidence is the user-assessed credibility of a piece of evidence.
type Confidence string

const (
	ConfidenceHigh   Confidence = "high"
	ConfidenceMedium Confidence = "medium"
	ConfidenceLow    Confidence = "low"
)

func validConfidence(c Confidence) bool {
	switch c {
	case ConfidenceHigh, ConfidenceMedium, ConfidenceLow:
		return true
	}
	return false
}

// AuditAction enumerates the changes that are kept on record in the JSON audit log.
type AuditAction string

const (
	AuditAdd        AuditAction = "add"
	AuditUpdate     AuditAction = "update"
	AuditLock       AuditAction = "lock"
	AuditUnlock     AuditAction = "unlock"
	AuditConfidence AuditAction = "confidence"
	AuditScope      AuditAction = "scope"
)

// Evidence is one version of one piece of evidence attached to a conclusion.
// New information about the same claim becomes a new version instead of
// overwriting the previous one, so parallel versions are retained.
type Evidence struct {
	ID         string     `json:"id"`
	Conclusion string     `json:"conclusion"`
	Stance     Stance     `json:"stance"`
	Source     string     `json:"source"`
	Title      string     `json:"title"`
	Content    string     `json:"content"`
	Version    int        `json:"version"`
	Supersedes string     `json:"supersedes,omitempty"`
	Confidence Confidence `json:"confidence"`
	Scope      string     `json:"scope"`
	Locked     bool       `json:"locked"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
}

// Expired reports whether the evidence is past its expiry at time now.
func (e Evidence) Expired(now time.Time) bool {
	return e.ExpiresAt != nil && now.After(*e.ExpiresAt)
}

// Group returns the display group the evidence belongs to at time now.
func (e Evidence) Group(now time.Time) Stance {
	if e.Expired(now) {
		return "expired"
	}
	return e.Stance
}

// AuditEntry is an immutable record of a credibility, scope or lock change.
type AuditEntry struct {
	Time       time.Time   `json:"time"`
	Action     AuditAction `json:"action"`
	EvidenceID string      `json:"evidence_id"`
	Field      string      `json:"field,omitempty"`
	From       string      `json:"from,omitempty"`
	To         string      `json:"to,omitempty"`
	Note       string      `json:"note,omitempty"`
}

// StoreFile is the on-disk JSON representation of the evidence store.
type StoreFile struct {
	UpdatedAt time.Time    `json:"updated_at"`
	Evidence  []Evidence   `json:"evidence"`
	Audit     []AuditEntry `json:"audit"`
}
