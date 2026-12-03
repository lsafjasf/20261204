// Package conv implements budget-triggered conversation compression with
// locked-message protection, mock-driven retention/candidates, visible diffs,
// incremental summary recomputation and JSON/HTML persistence.
//
// It depends only on the Go 1.24 standard library.
package conv

import "time"

// Role is the speaker role of a conversation message.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
	RoleSystem    Role = "system"
)

// Message is one entry in the append-only conversation transcript.
type Message struct {
	ID         string    `json:"id"`
	Role       Role      `json:"role"`
	Content    string    `json:"content"`
	CreatedAt  time.Time `json:"created_at"`
	Locked     bool      `json:"locked,omitempty"`
	Kind       string    `json:"kind,omitempty"`
	Tool       string    `json:"tool,omitempty"`
	ToolCallID string    `json:"tool_call_id,omitempty"`
}

// Goal is a tracked objective. Only status "active" goals are unfinished and
// must survive compression.
type Goal struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Status      string `json:"status"`
}

// HardConstraint is a user/system constraint. Its Retained decision is supplied
// by the local mock retention fixture.
type HardConstraint struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Retained    bool   `json:"retained"`
	Reason      string `json:"reason,omitempty"`
}

// MessagesFixture is the local mock conversation file.
type MessagesFixture struct {
	Source      string    `json:"source"`
	Description string    `json:"description"`
	Messages    []Message `json:"messages"`
}

// GoalsFixture is the local mock goals file.
type GoalsFixture struct {
	Source string `json:"source"`
	Goals  []Goal `json:"goals"`
}

// RetentionFixture is the local mock hard-constraint retention file.
type RetentionFixture struct {
	Source      string           `json:"source"`
	UpdatedAt   time.Time        `json:"updated_at"`
	Description string           `json:"description"`
	Constraints []HardConstraint `json:"constraints"`
}

// SummaryCandidate is a mock-provided summary candidate.
type SummaryCandidate struct {
	ID     string   `json:"id"`
	Score  float64  `json:"score"`
	Source string   `json:"source"`
	Covers []string `json:"covers"`
	Text   string   `json:"text"`
}

// CandidatesFixture is the local mock summary candidates file.
type CandidatesFixture struct {
	Source        string             `json:"source"`
	UpdatedAt     time.Time          `json:"updated_at"`
	SelectionRule string             `json:"selection_rule"`
	Candidates    []SummaryCandidate `json:"candidates"`
}

// Budget describes the compression budget and its threshold.
type Budget struct {
	Limit        int     `json:"limit"`
	TriggerRatio float64 `json:"trigger_ratio"`
	UsedTokens   int     `json:"used_tokens"`
	Threshold    int     `json:"threshold"`
}

// ShouldCompress reports whether the used budget crosses the trigger threshold.
func (b Budget) ShouldCompress() bool {
	return b.UsedTokens >= b.Threshold
}

// OpType classifies a diff operation.
type OpType string

const (
	OpEqual  OpType = "equal"
	OpInsert OpType = "insert"
	OpDelete OpType = "delete"
)

// DiffOp is one line-level difference between before and after renders.
type DiffOp struct {
	Type     OpType `json:"type"`
	BeforeNo int    `json:"before_line,omitempty"`
	AfterNo  int    `json:"after_line,omitempty"`
	Text     string `json:"text"`
}

// DiffStats holds aggregate diff metrics.
type DiffStats struct {
	BeforeLines      int     `json:"before_lines"`
	AfterLines       int     `json:"after_lines"`
	EqualLines       int     `json:"equal_lines"`
	InsertedLines    int     `json:"inserted_lines"`
	DeletedLines     int     `json:"deleted_lines"`
	BeforeTokens     int     `json:"before_tokens"`
	AfterTokens      int     `json:"after_tokens"`
	ReductionPercent float64 `json:"reduction_percent"`
}

// DiffReport is the persisted before/after difference.
type DiffReport struct {
	Ops     []DiffOp  `json:"ops"`
	Unified string    `json:"unified"`
	Stats   DiffStats `json:"stats"`
}

// SummaryVersion is one immutable summary revision. Versions are appended to
// summary_versions.json; incremental revisions reference their base version.
type SummaryVersion struct {
	Version          int       `json:"version"`
	CreatedAt        time.Time `json:"created_at"`
	BaseVersion      int       `json:"base_version"`
	CandidateID      string    `json:"candidate_id,omitempty"`
	Source           string    `json:"source"`
	Text             string    `json:"text"`
	Incremental      bool      `json:"incremental"`
	RecomputedScope  string    `json:"recomputed_scope"`
	AddedMessageIDs  []string  `json:"added_message_ids,omitempty"`
	CoveredThroughID string    `json:"covered_through_id,omitempty"`
	ProcessedTokens  int       `json:"processed_tokens"`
}

// LockedMessage is a user-locked message with lock provenance.
type LockedMessage struct {
	Message    Message   `json:"message"`
	LockedAt   time.Time `json:"locked_at"`
	LockSource string    `json:"lock_source"`
}

// LockedMessagesFile is the locked_messages.json payload.
type LockedMessagesFile struct {
	UpdatedAt time.Time       `json:"updated_at"`
	Count     int             `json:"count"`
	Locked    []LockedMessage `json:"locked"`
}

// CompressionRecord is one full compression event including the diff.
type CompressionRecord struct {
	ID                   string           `json:"id"`
	Seq                  int              `json:"seq"`
	TriggeredAt          time.Time        `json:"triggered_at"`
	Reason               string           `json:"reason"`
	Budget               Budget           `json:"budget"`
	BeforeRendered       string           `json:"before_rendered"`
	AfterRendered        string           `json:"after_rendered"`
	BeforeTokens         int              `json:"before_tokens"`
	AfterTokens          int              `json:"after_tokens"`
	KeptMessageIDs       []string         `json:"kept_message_ids"`
	RemovedMessageIDs    []string         `json:"removed_message_ids"`
	LockedKeptIDs        []string         `json:"locked_kept_ids"`
	GoalsEvaluated       []Goal           `json:"goals_evaluated"`
	GoalsKept            []Goal           `json:"goals_kept"`
	ConstraintsEvaluated []HardConstraint `json:"constraints_evaluated"`
	ConstraintsKept      []HardConstraint `json:"constraints_kept"`
	ToolResultsKept      []Message        `json:"tool_results_kept"`
	Summary              SummaryVersion   `json:"summary"`
	Diff                 DiffReport       `json:"diff"`
}

// CompressionDiffFile is the compression_diffs.json payload.
type CompressionDiffFile struct {
	UpdatedAt time.Time           `json:"updated_at"`
	Count     int                 `json:"count"`
	Records   []CompressionRecord `json:"records"`
}

// SummaryVersionsFile is the summary_versions.json payload.
type SummaryVersionsFile struct {
	UpdatedAt time.Time        `json:"updated_at"`
	Count     int              `json:"count"`
	Versions  []SummaryVersion `json:"versions"`
}
