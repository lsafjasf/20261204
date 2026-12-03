// Package sessionmigrate implements versioned migration of session state
// (messages, branches, summaries and resumable tool plans) from
// session-state/1.0 to session-state/2.0.
//
// The implementation depends only on the Go 1.24 standard library.
// Compatibility verdicts for unknown fields and enum values are produced by
// a deterministic local mock judge; no remote model is contacted.
package sessionmigrate

const (
	// SchemaV1 is the legacy on-disk session schema understood by old clients.
	SchemaV1 = "session-state/1.0"
	// SchemaV2 is the upgraded session schema with structured positions,
	// scoped summaries/plans and explicit branch relations.
	SchemaV2 = "session-state/2.0"

	JudgeName     = "local-mock-compat-judge"
	JudgeVersion  = "1.0.0"
	JudgeMode     = "deterministic-local"
	JudgeReplaces = "remote-compatibility-model"
	JudgeNote     = "本地 mock 替代真实兼容性模型：所有判定由脚本规则确定性产出，无网络调用。"

	ModulePath = "github.com/lsafjasf/20261204/sessionmigrate"

	StatusSucceeded       = "succeeded"
	StatusRolledBack      = "rolled_back"
	StatusAlreadyMigrated = "already_migrated"

	RollbackRetained   = "retained"
	RollbackRestored   = "restored"
	RollbackRolledBack = "rolled_back"

	StageOK    = "ok"
	StageError = "error"

	DecisionMap        = "map"
	DecisionDropLegacy = "drop_legacy"
	DecisionDrop       = "drop"
	DecisionPreserve   = "preserve"
	DecisionBlock      = "block"

	SourceInput   = "input"
	SourceUpgrade = "upgrade"

	KindUnknownField = "unknown_field"
	KindUnknownEnum  = "unknown_enum"
	KindNewStructure = "new_structure"
	KindRenamed      = "renamed_field"
	KindNewRelation  = "new_relation"
)

// LegacyClient describes an old client that only understands schema v1.
type LegacyClient struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Version string `json:"version"`
	Schema  string `json:"schema"`
}

// Stage is one named step of a migration run.
type Stage struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	At     string `json:"at"`
	Detail string `json:"detail"`
}

// Finding is a single compatibility observation, either from scanning the
// legacy input or from the v1 -> v2 structural diff.
type Finding struct {
	Source        string `json:"source"`
	Path          string `json:"path"`
	Field         string `json:"field"`
	Kind          string `json:"kind"`
	Actual        string `json:"actual,omitempty"`
	Client        string `json:"client,omitempty"`
	ClientVersion string `json:"client_version,omitempty"`
}

// Verdict is the mock judge's decision for one finding.
type Verdict struct {
	FindingPath    string `json:"finding_path"`
	Source         string `json:"source"`
	Kind           string `json:"kind"`
	Actual         string `json:"actual,omitempty"`
	Decision       string `json:"decision"`
	LegacyReadable bool   `json:"legacy_readable"`
	Reason         string `json:"reason"`
	Judge          string `json:"judge"`
	CaseID         string `json:"case_id"`
}

// CompatSummary aggregates verdicts for a migration.
type CompatSummary struct {
	Total            int            `json:"total"`
	BySource         map[string]int `json:"by_source"`
	ByDecision       map[string]int `json:"by_decision"`
	Blocked          bool           `json:"blocked"`
	LegacyCompatible bool           `json:"legacy_compatible"`
	Judge            string         `json:"judge"`
}

// GraphReport is the branch graph topology checksum and rendering.
type GraphReport struct {
	Nodes             int      `json:"nodes"`
	ParentEdges       int      `json:"parent_edges"`
	MergeEdges        int      `json:"merge_edges"`
	Roots             []string `json:"roots"`
	EdgeLines         []string `json:"edge_lines"`
	FingerprintBefore string   `json:"fingerprint_before"`
	FingerprintAfter  string   `json:"fingerprint_after"`
	Preserved         bool     `json:"preserved"`
	Tree              string   `json:"tree"`
}

// Counts summarizes the migrated record counts.
type Counts struct {
	MessagesBefore  int `json:"messages_before"`
	MessagesAfter   int `json:"messages_after"`
	Branches        int `json:"branches"`
	Summaries       int `json:"summaries"`
	ToolPlans       int `json:"tool_plans"`
	UnknownFindings int `json:"unknown_findings"`
	BlockedVerdicts int `json:"blocked_verdicts"`
}

// RollbackInfo records a performed rollback (automatic or manual).
type RollbackInfo struct {
	Performed           bool   `json:"performed"`
	Manual              bool   `json:"manual"`
	At                  string `json:"at"`
	Reason              string `json:"reason"`
	RestoredSHA256      string `json:"restored_sha256"`
	RollbackPointStatus string `json:"rollback_point_status"`
}

// LegacyInfo describes the strict v1 projection written for old clients.
type LegacyInfo struct {
	File             string `json:"file"`
	StrictV1DecodeOK bool   `json:"strict_v1_decode_ok"`
	Bytes            int    `json:"bytes"`
	DroppedForLegacy int    `json:"dropped_for_legacy"`
}

// Record is the full migration log persisted as JSON and served by the API.
type Record struct {
	MigrationID        string         `json:"migration_id"`
	SessionID          string         `json:"session_id"`
	Trigger            string         `json:"trigger"`
	StartedAt          string         `json:"started_at"`
	FinishedAt         string         `json:"finished_at,omitempty"`
	FromVersion        string         `json:"from_version"`
	ToVersion          string         `json:"to_version"`
	Status             string         `json:"status"`
	FailStage          string         `json:"fail_stage,omitempty"`
	FailReason         string         `json:"fail_reason,omitempty"`
	Stages             []Stage        `json:"stages"`
	InputFindings      []Finding      `json:"input_findings,omitempty"`
	Findings           []Finding      `json:"findings"`
	Verdicts           []Verdict      `json:"verdicts"`
	Compat             *CompatSummary `json:"compat,omitempty"`
	Graph              *GraphReport   `json:"graph"`
	Counts             Counts         `json:"counts"`
	SnapshotFile       string         `json:"snapshot_file,omitempty"`
	SnapshotSHA256     string         `json:"snapshot_sha256,omitempty"`
	RollbackPointID    string         `json:"rollback_point_id,omitempty"`
	Rollback           *RollbackInfo  `json:"rollback,omitempty"`
	Legacy             *LegacyInfo    `json:"legacy,omitempty"`
	CurrentSchemaAfter string         `json:"current_schema_after,omitempty"`
}

// RollbackPoint is a retained restore point backed by an old-structure snapshot.
type RollbackPoint struct {
	RollbackPointID string `json:"rollback_point_id"`
	MigrationID     string `json:"migration_id"`
	SessionID       string `json:"session_id"`
	CreatedAt       string `json:"created_at"`
	SessionFile     string `json:"session_file"`
	SnapshotFile    string `json:"snapshot_file"`
	SnapshotSHA256  string `json:"snapshot_sha256"`
	OriginalSchema  string `json:"original_schema"`
	Status          string `json:"status"`
	Reason          string `json:"reason"`
}

// SnapshotMeta describes a snapshot file on disk.
type SnapshotMeta struct {
	RelPath     string `json:"rel_path"`
	SessionID   string `json:"session_id"`
	MigrationID string `json:"migration_id"`
	Bytes       int    `json:"bytes"`
	ModTime     string `json:"mod_time"`
	SHA256      string `json:"sha256"`
}

// SessionSummary is the per-session row shown by the recovery console.
type SessionSummary struct {
	ID              string `json:"id"`
	File            string `json:"file"`
	SchemaVersion   string `json:"schema_version"`
	Bytes           int    `json:"bytes"`
	ModTime         string `json:"mod_time"`
	Branches        int    `json:"branches"`
	Messages        int    `json:"messages"`
	Summaries       int    `json:"summaries"`
	ToolPlans       int    `json:"tool_plans"`
	LastMigrationID string `json:"last_migration_id"`
	LastStatus      string `json:"last_status"`
}

// ReportState is the persisted-data section of the recovery report.
type ReportState struct {
	GeneratedAt    string           `json:"generated_at"`
	DataDir        string           `json:"data_dir"`
	Judge          string           `json:"judge"`
	Sessions       []SessionSummary `json:"sessions"`
	Records        []*Record        `json:"records"`
	RollbackPoints []RollbackPoint  `json:"rollback_points"`
	Snapshots      []SnapshotMeta   `json:"snapshots"`
}

// Totals are the aggregate counters shown on the recovery page.
type Totals struct {
	Sessions        int `json:"sessions"`
	Records         int `json:"records"`
	Succeeded       int `json:"succeeded"`
	RolledBack      int `json:"rolled_back"`
	AlreadyMigrated int `json:"already_migrated"`
	RollbackPoints  int `json:"rollback_points"`
	Snapshots       int `json:"snapshots"`
	Findings        int `json:"findings"`
	BlockedVerdicts int `json:"blocked_verdicts"`
	GraphsPreserved int `json:"graphs_preserved"`
	GraphsBroken    int `json:"graphs_broken"`
}

// Report is the full document served at /api/recovery and written to JSON.
type Report struct {
	GeneratedAt   string         `json:"generated_at"`
	Toolchain     string         `json:"toolchain"`
	Module        string         `json:"module"`
	MockModel     MockModelInfo  `json:"mock_model"`
	LegacyClients []LegacyClient `json:"legacy_clients"`
	Totals        Totals         `json:"totals"`
	State         ReportState    `json:"state"`
}

// MockModelInfo describes the deterministic local judge replacement.
type MockModelInfo struct {
	Name     string `json:"name"`
	Version  string `json:"version"`
	Replaces string `json:"replaces"`
	Mode     string `json:"mode"`
	Note     string `json:"note"`
}

// MockModel returns the static descriptor embedded in every report.
func MockModel() MockModelInfo {
	return MockModelInfo{
		Name:     JudgeName,
		Version:  JudgeVersion,
		Replaces: JudgeReplaces,
		Mode:     JudgeMode,
		Note:     JudgeNote,
	}
}

// LegacyClients returns the old clients the strict projection must keep readable.
func LegacyClients() []LegacyClient {
	return []LegacyClient{
		{ID: "desktop-old", Label: "桌面旧客户端", Version: "1.4.0", Schema: SchemaV1},
		{ID: "mobile-old", Label: "移动旧客户端", Version: "2.1.3", Schema: SchemaV1},
	}
}
