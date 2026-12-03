// Package model defines the domain types for the index health check,
// difference ledger and rebuild plan.
package model

import "time"

// DiffKind enumerates every reconciled index discrepancy category.
type DiffKind string

const (
	KindDocCount          DiffKind = "doc_count"          // 文档数
	KindShardCount        DiffKind = "shard_count"        // 分片数
	KindContentHash       DiffKind = "content_hash"       // 内容哈希
	KindPermissionLabel   DiffKind = "permission_label"   // 权限标签
	KindOrphanSegment     DiffKind = "orphan_segment"     // 孤儿片段
	KindMissingSegment    DiffKind = "missing_segment"    // 引用片段文件缺失
	KindSegmentMembership DiffKind = "segment_membership" // 片段成员与拓扑不一致
)

// Diff statuses in the persistent difference ledger.
const (
	DiffOpen    = "open"
	DiffFixed   = "fixed"
	DiffSkipped = "skipped"
)

// Severity levels.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
)

// Document is a source-of-truth corpus document.
type Document struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Content   string   `json:"content"`
	Labels    []string `json:"labels"`
	UpdatedAt string   `json:"updated_at,omitempty"`
}

// Topology describes the desired shard / segment layout.
type Topology struct {
	IndexID      string      `json:"index_id"`
	ShardCount   int         `json:"shard_count"`
	SegmentCount int         `json:"segment_count"`
	Shards       []TopoShard `json:"shards"`
}

// TopoShard is the desired layout of one shard.
type TopoShard struct {
	ID       string        `json:"id"`
	Segments []TopoSegment `json:"segments"`
}

// TopoSegment is the desired layout of one fragment.
type TopoSegment struct {
	ID     string   `json:"id"`
	DocIDs []string `json:"doc_ids"`
}

// IndexDocument is the per-document record stored in the live manifest.
type IndexDocument struct {
	Shard   string   `json:"shard"`
	Segment string   `json:"segment"`
	Hash    string   `json:"hash"`
	Labels  []string `json:"labels"`
}

// Shard is a manifest shard with its referenced segment ids.
type Shard struct {
	ID         string   `json:"id"`
	SegmentIDs []string `json:"segment_ids"`
}

// Manifest is the live index metadata.
type Manifest struct {
	IndexID      string                   `json:"index_id"`
	Generation   int                      `json:"generation"`
	DocCount     int                      `json:"doc_count"`
	ShardCount   int                      `json:"shard_count"`
	SegmentCount int                      `json:"segment_count"`
	Shards       []Shard                  `json:"shards"`
	Documents    map[string]IndexDocument `json:"documents"`
}

// SegmentFile is the on-disk fragment payload.
type SegmentFile struct {
	ID       string   `json:"id"`
	Shard    string   `json:"shard"`
	DocIDs   []string `json:"doc_ids"`
	Checksum string   `json:"checksum"`
}

// ActivePointer records which index manifest is currently serving.
type ActivePointer struct {
	ActiveIndex string      `json:"active_index"`
	IndexID     string      `json:"index_id"`
	Generation  int         `json:"generation"`
	Validated   bool        `json:"validated"`
	UpdatedAt   time.Time   `json:"updated_at"`
	SwitchedAt  *time.Time  `json:"switched_at,omitempty"`
	Previous    string      `json:"previous,omitempty"`
	Gate        *GateResult `json:"gate,omitempty"`
}

// Diff is one item in the difference ledger.
type Diff struct {
	ID         string     `json:"id"`
	Key        string     `json:"key"`
	Kind       DiffKind   `json:"kind"`
	Category   string     `json:"category"`
	Severity   string     `json:"severity"`
	Scope      string     `json:"scope"`
	Expected   string     `json:"expected"`
	Actual     string     `json:"actual"`
	Message    string     `json:"message"`
	FixAction  string     `json:"fix_action"`
	Status     string     `json:"status"`
	DetectedAt time.Time  `json:"detected_at"`
	FixedAt    *time.Time `json:"fixed_at,omitempty"`
	FixNote    string     `json:"fix_note,omitempty"`
}

// DiffSummary counts ledger items.
type DiffSummary struct {
	Total  int            `json:"total"`
	Open   int            `json:"open"`
	Fixed  int            `json:"fixed"`
	ByKind map[string]int `json:"by_kind"`
}

// DifferencesFile is the persisted difference list (差异清单).
type DifferencesFile struct {
	GeneratedAt time.Time   `json:"generated_at"`
	Root        string      `json:"root"`
	Summary     DiffSummary `json:"summary"`
	Diffs       []Diff      `json:"diffs"`
}

// CheckResult is one health-check category result.
type CheckResult struct {
	Name     string `json:"name"`
	Title    string `json:"title"`
	OK       bool   `json:"ok"`
	Expected string `json:"expected"`
	Actual   string `json:"actual"`
	Details  string `json:"details,omitempty"`
}

// MockComparison is one content comparison result carried by the local mock.
type MockComparison struct {
	DocID        string `json:"doc_id"`
	Verdict      string `json:"verdict"`
	ExpectedHash string `json:"expected_hash,omitempty"`
	ObservedHash string `json:"observed_hash,omitempty"`
	Note         string `json:"note,omitempty"`
	Source       string `json:"source"`
}

// HealthReport is the full point-in-time health snapshot.
type HealthReport struct {
	GeneratedAt time.Time        `json:"generated_at"`
	Root        string           `json:"root"`
	OverallOK   bool             `json:"overall_ok"`
	Summary     DiffSummary      `json:"summary"`
	Checks      []CheckResult    `json:"checks"`
	MockStatus  string           `json:"mock_status"`
	MockURL     string           `json:"mock_url,omitempty"`
	Comparisons []MockComparison `json:"comparisons,omitempty"`
	Diffs       []Diff           `json:"diffs"`
	Gate        *GateResult      `json:"gate,omitempty"`
	Active      *ActivePointer   `json:"active,omitempty"`
}

// GateItem is one pre-switch validation criterion.
type GateItem struct {
	Name     string `json:"name"`
	Title    string `json:"title"`
	OK       bool   `json:"ok"`
	Expected string `json:"expected"`
	Actual   string `json:"actual"`
	Message  string `json:"message"`
}

// GateResult is the document-count / segment-count / content-hash gate.
type GateResult struct {
	OK        bool       `json:"ok"`
	CheckedAt time.Time  `json:"checked_at"`
	MockOK    bool       `json:"mock_ok"`
	Items     []GateItem `json:"items"`
}

// PlanStep is one ordered rebuild-plan action.
type PlanStep struct {
	Seq      int      `json:"seq"`
	ID       string   `json:"id"`
	Action   string   `json:"action"`
	Title    string   `json:"title"`
	Target   string   `json:"target"`
	DiffKeys []string `json:"diff_keys"`
	DiffIDs  []string `json:"diff_ids"`
	Detail   string   `json:"detail"`
	CLI      string   `json:"cli"`
	Status   string   `json:"status"`
}

// RebuildPlan is the persisted rebuild plan (重建计划).
type RebuildPlan struct {
	PlanID      string     `json:"plan_id"`
	GeneratedAt time.Time  `json:"generated_at"`
	Root        string     `json:"root"`
	Reason      string     `json:"reason"`
	TotalDiffs  int        `json:"total_diffs"`
	OpenDiffs   int        `json:"open_diffs"`
	Steps       []PlanStep `json:"steps"`
}

// RepairRecord is one append-only repair audit line.
type RepairRecord struct {
	At     time.Time `json:"at"`
	DiffID string    `json:"diff_id"`
	Key    string    `json:"key"`
	Action string    `json:"action"`
	OK     bool      `json:"ok"`
	Note   string    `json:"note"`
}

// SwitchReceipt records an atomic active-index switch.
type SwitchReceipt struct {
	SwitchedAt time.Time      `json:"switched_at"`
	Root       string         `json:"root"`
	Previous   *ActivePointer `json:"previous,omitempty"`
	Current    *ActivePointer `json:"current"`
	Gate       *GateResult    `json:"gate"`
	Switched   bool           `json:"switched"`
	Message    string         `json:"message"`
}
