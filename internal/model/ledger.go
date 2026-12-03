package model

import "time"

// ConflictStatus is the audit lifecycle status of a conflict source record.
type ConflictStatus string

const (
	ConflictOpen     ConflictStatus = "conflict" // 检出许可冲突，尚未解除
	ConflictResolved ConflictStatus = "resolved" // 已采用可替换来源，冲突解除
	ConflictBlocked  ConflictStatus = "blocked"  // 确认不可使用（含明确原因）
	ConflictClosed   ConflictStatus = "closed"   // 人工归档关闭
)

// ProcessingStatus is the workflow processing state of a record. It is kept
// orthogonal to ConflictStatus so the ledger can answer both "what is the
// audit verdict state" and "where is the item in the handling pipeline".
type ProcessingStatus string

const (
	ProcPending       ProcessingStatus = "pending"             // 刚检出，待处理
	ProcMockSuggested ProcessingStatus = "mock_suggested"      // 已取得本地 mock 替换建议
	ProcReplaced      ProcessingStatus = "replacement_applied" // 已应用替换来源
	ProcUnusable      ProcessingStatus = "unusable"            // 已判定不可使用并记录原因
	ProcClosed        ProcessingStatus = "closed"              // 已人工关闭
)

// ExportStatus is the lifecycle status of an audit export record.
const (
	ExportPending   = "pending"
	ExportCompleted = "completed"
	ExportFailed    = "failed"
)

// ExportProcessing is the pipeline state of an export record.
const (
	ExportProcRequested = "requested"
	ExportProcRendering = "rendering"
	ExportProcWritten   = "written"
	ExportProcFailed    = "failed"
)

// Decision is the human-or-system resolution of one conflict.
type Decision struct {
	Action            string    `json:"action"` // replace | mark_unusable | close
	CandidateID       string    `json:"candidate_id,omitempty"`
	EffectiveSourceID string    `json:"effective_source_id,omitempty"`
	Reason            string    `json:"reason,omitempty"`
	DecidedBy         string    `json:"decided_by"`
	DecidedAt         time.Time `json:"decided_at"`
}

// Candidate is a mock replacement after the audit engine re-checks it.
type Candidate struct {
	SourceID    string      `json:"source_id"`
	Title       string      `json:"title"`
	Publisher   string      `json:"publisher"`
	Reason      string      `json:"reason"`
	Score       float64     `json:"score"`
	License     License     `json:"license"`
	PageURL     string      `json:"page_url,omitempty"`
	Eligible    bool        `json:"eligible"`
	Checks      []Violation `json:"checks,omitempty"`
	EvaluatedAt time.Time   `json:"evaluated_at"`
}

// ConflictSnapshot is the point-in-time state embedded in every history
// entry, so each transition preserves a full historical snapshot.
type ConflictSnapshot struct {
	ID               string           `json:"id"`
	Status           ConflictStatus   `json:"status"`
	ProcessingStatus ProcessingStatus `json:"processing_status"`
	ViolationKinds   []ViolationKind  `json:"violation_kinds"`
	CandidateCount   int              `json:"candidate_count"`
	EligibleCount    int              `json:"eligible_count"`
	Decision         *Decision        `json:"decision,omitempty"`
	UpdatedAt        time.Time        `json:"updated_at"`
}

// ConflictHistoryEntry is one append-only transition with its snapshot.
type ConflictHistoryEntry struct {
	Seq            int              `json:"seq"`
	At             time.Time        `json:"at"`
	Actor          string           `json:"actor"`
	Action         string           `json:"action"`
	Note           string           `json:"note,omitempty"`
	FromStatus     ConflictStatus   `json:"from_status,omitempty"`
	ToStatus       ConflictStatus   `json:"to_status,omitempty"`
	FromProcessing ProcessingStatus `json:"from_processing_status,omitempty"`
	ToProcessing   ProcessingStatus `json:"to_processing_status,omitempty"`
	Snapshot       ConflictSnapshot `json:"snapshot"`
}

// ConflictRecord is one conflict source in the persistent conflict ledger.
type ConflictRecord struct {
	ID                  string                 `json:"id"`
	CitationID          string                 `json:"citation_id"`
	KnowledgeID         string                 `json:"knowledge_id"`
	CitationTitle       string                 `json:"citation_title"`
	SourceID            string                 `json:"source_id"`
	SourceTitle         string                 `json:"source_title"`
	AuditAt             time.Time              `json:"audit_at"`
	Region              string                 `json:"region"`
	IntendedUses        []Use                  `json:"intended_uses"`
	Violations          []Violation            `json:"violations"`
	LicensePage         *LicensePage           `json:"license_page,omitempty"`
	Candidates          []Candidate            `json:"candidates"`
	MockVersion         string                 `json:"mock_version,omitempty"`
	MockSuggestedAt     *time.Time             `json:"mock_suggested_at,omitempty"`
	MockError           string                 `json:"mock_error,omitempty"`
	NoReplacementReason string                 `json:"no_replacement_reason,omitempty"`
	Status              ConflictStatus         `json:"status"`
	ProcessingStatus    ProcessingStatus       `json:"processing_status"`
	Decision            *Decision              `json:"decision,omitempty"`
	CreatedAt           time.Time              `json:"created_at"`
	UpdatedAt           time.Time              `json:"updated_at"`
	History             []ConflictHistoryEntry `json:"history"`
}

// Snapshot captures the record state at the current moment.
func (r ConflictRecord) Snapshot() ConflictSnapshot {
	kinds := make([]ViolationKind, 0, len(r.Violations))
	for _, v := range r.Violations {
		kinds = append(kinds, v.Kind)
	}
	eligible := 0
	for _, c := range r.Candidates {
		if c.Eligible {
			eligible++
		}
	}
	var decision *Decision
	if r.Decision != nil {
		d := *r.Decision
		decision = &d
	}
	return ConflictSnapshot{
		ID:               r.ID,
		Status:           r.Status,
		ProcessingStatus: r.ProcessingStatus,
		ViolationKinds:   kinds,
		CandidateCount:   len(r.Candidates),
		EligibleCount:    eligible,
		Decision:         decision,
		UpdatedAt:        r.UpdatedAt,
	}
}

// ConflictLedger is the JSON file that stores every conflict source.
type ConflictLedger struct {
	Version   int              `json:"version"`
	UpdatedAt time.Time        `json:"updated_at"`
	Conflicts []ConflictRecord `json:"conflicts"`
}

// ExportSnapshot is the historical snapshot of an export record.
type ExportSnapshot struct {
	ID               string    `json:"id"`
	Format           string    `json:"format"`
	Status           string    `json:"status"`
	ProcessingStatus string    `json:"processing_status"`
	FileName         string    `json:"file_name"`
	TotalCitations   int       `json:"total_citations"`
	Compliant        int       `json:"compliant"`
	ConflictCount    int       `json:"conflict_count"`
	At               time.Time `json:"at"`
}

// ExportHistoryEntry is one append-only export transition with a snapshot.
type ExportHistoryEntry struct {
	Seq            int            `json:"seq"`
	At             time.Time      `json:"at"`
	Actor          string         `json:"actor"`
	Action         string         `json:"action"`
	Note           string         `json:"note,omitempty"`
	FromStatus     string         `json:"from_status,omitempty"`
	ToStatus       string         `json:"to_status,omitempty"`
	FromProcessing string         `json:"from_processing_status,omitempty"`
	ToProcessing   string         `json:"to_processing_status,omitempty"`
	Snapshot       ExportSnapshot `json:"snapshot"`
}

// ExportRecord is one audit export entry in the export ledger JSON file.
type ExportRecord struct {
	ID               string               `json:"id"`
	Format           string               `json:"format"` // json | csv
	Scope            string               `json:"scope"`
	RunID            string               `json:"run_id,omitempty"`
	FileName         string               `json:"file_name"`
	FilePath         string               `json:"file_path"`
	SHA256           string               `json:"sha256,omitempty"`
	Bytes            int64                `json:"bytes,omitempty"`
	TotalCitations   int                  `json:"total_citations"`
	Compliant        int                  `json:"compliant"`
	ConflictCount    int                  `json:"conflict_count"`
	Status           string               `json:"status"`
	ProcessingStatus string               `json:"processing_status"`
	CreatedAt        time.Time            `json:"created_at"`
	UpdatedAt        time.Time            `json:"updated_at"`
	History          []ExportHistoryEntry `json:"history"`
}

// Snapshot captures the export record at the current moment.
func (e ExportRecord) Snapshot(at time.Time) ExportSnapshot {
	return ExportSnapshot{
		ID:               e.ID,
		Format:           e.Format,
		Status:           e.Status,
		ProcessingStatus: e.ProcessingStatus,
		FileName:         e.FileName,
		TotalCitations:   e.TotalCitations,
		Compliant:        e.Compliant,
		ConflictCount:    e.ConflictCount,
		At:               at,
	}
}

// ExportLedger is the JSON file storing every audit export record.
type ExportLedger struct {
	Version   int            `json:"version"`
	UpdatedAt time.Time      `json:"updated_at"`
	Exports   []ExportRecord `json:"exports"`
}

// Finding is the per-citation audit result.
type Finding struct {
	Citation    CitationRequest `json:"citation"`
	Source      Source          `json:"source"`
	Verdict     string          `json:"verdict"` // compliant | conflict
	Violations  []Violation     `json:"violations,omitempty"`
	Warnings    []string        `json:"warnings,omitempty"`
	LicensePage *LicensePage    `json:"license_page,omitempty"`
	ConflictID  string          `json:"conflict_id,omitempty"`
	EvaluatedAt time.Time       `json:"evaluated_at"`
}

// AuditSummary counts report outcomes.
type AuditSummary struct {
	Total            int            `json:"total"`
	Compliant        int            `json:"compliant"`
	Conflict         int            `json:"conflict"`
	Open             int            `json:"open"`
	Resolved         int            `json:"resolved"`
	Blocked          int            `json:"blocked"`
	Closed           int            `json:"closed"`
	ReplacementReady int            `json:"replacement_ready"`
	ByKind           map[string]int `json:"by_kind"`
}

// AuditReport is the point-in-time audit result and the export payload.
type AuditReport struct {
	RunID       string           `json:"run_id"`
	GeneratedAt time.Time        `json:"generated_at"`
	AuditAt     time.Time        `json:"audit_at"`
	Root        string           `json:"root,omitempty"`
	MockURL     string           `json:"mock_url,omitempty"`
	Summary     AuditSummary     `json:"summary"`
	Findings    []Finding        `json:"findings"`
	Conflicts   []ConflictRecord `json:"conflicts"`
}
