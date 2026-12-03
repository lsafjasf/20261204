// Package planner orchestrates the three-tier budget gate: it counts the
// locked / goal / history ledgers, applies the deterministic tiered
// compression, evaluates the hard-constraint floor, attributes over-limit
// sources and assembles the compression snapshot and report.
package planner

// Ledger is the token accounting for the three layers plus request overhead.
type Ledger struct {
	LockedTokens   int `json:"locked_tokens"`
	GoalTokens     int `json:"goal_tokens"`
	HistoryTokens  int `json:"history_tokens"`
	OverheadTokens int `json:"overhead_tokens"`
	TotalTokens    int `json:"total_tokens"`
}

// Item is one auditable entry inside a layer snapshot.
type Item struct {
	ID             string `json:"id"`
	Layer          string `json:"layer"`
	Kind           string `json:"kind"`
	Role           string `json:"role,omitempty"`
	Hard           bool   `json:"hard"`
	BeforeTokens   int    `json:"before_tokens"`
	AfterTokens    int    `json:"after_tokens"`
	BeforeSHA256   string `json:"before_sha256"`
	AfterSHA256    string `json:"after_sha256"`
	BeforePreview  string `json:"before_preview"`
	AfterPreview   string `json:"after_preview"`
	Action         string `json:"action"`
	Changed        bool   `json:"changed"`
	MockResponseID string `json:"mock_response_id,omitempty"`
}

// LayerSnapshot groups the items and ledger of one compression layer.
type LayerSnapshot struct {
	Layer        string `json:"layer"`
	Label        string `json:"label"`
	BeforeTokens int    `json:"before_tokens"`
	AfterTokens  int    `json:"after_tokens"`
	SavedTokens  int    `json:"saved_tokens"`
	Items        []Item `json:"items"`
}

// Step is one compression action in the timeline. Every step carries the
// re-estimated running total after that step.
type Step struct {
	Seq                 int    `json:"seq"`
	Round               int    `json:"round"`
	Layer               string `json:"layer"`
	Action              string `json:"action"`
	TargetID            string `json:"target_id"`
	Detail              string `json:"detail"`
	BeforeTokens        int    `json:"before_tokens"`
	AfterTokens         int    `json:"after_tokens"`
	SavedTokens         int    `json:"saved_tokens"`
	EstimatedTotalAfter int    `json:"estimated_total_after"`
	MockResponseID      string `json:"mock_response_id,omitempty"`
}

// MockCall records one local mock response registration.
type MockCall struct {
	Scope          string `json:"scope"`
	TargetID       string `json:"target_id"`
	MockResponseID string `json:"mock_response_id"`
	Decision       string `json:"decision"`
	Source         string `json:"source"`
}

// Snapshot is the full compression audit record written back to the input.
type Snapshot struct {
	RequestID string          `json:"request_id"`
	Baseline  Ledger          `json:"baseline"`
	Final     Ledger          `json:"final"`
	Layers    []LayerSnapshot `json:"layers"`
	Steps     []Step          `json:"steps"`
	MockCalls []MockCall      `json:"mock_calls"`
	Rounds    int             `json:"rounds"`
	StopStage string          `json:"stop_stage,omitempty"`
}

// Source is one over-limit attribution entry.
type Source struct {
	Layer      string  `json:"layer"`
	LayerLabel string  `json:"layer_label"`
	ItemID     string  `json:"item_id"`
	Kind       string  `json:"kind"`
	Tokens     int     `json:"tokens"`
	SharePct   float64 `json:"share_pct"`
	Hard       bool    `json:"hard"`
	SHA256     string  `json:"sha256"`
	Preview    string  `json:"preview"`
}

// OverlimitSource is the structured stop reason returned when a hard
// constraint floor (or the post-compression budget) cannot be satisfied.
type OverlimitSource struct {
	Code                 string   `json:"code"`
	Message              string   `json:"message"`
	Stage                string   `json:"stage"`
	ContextWindow        int      `json:"context_window"`
	ReserveOutputTokens  int      `json:"reserve_output_tokens"`
	SafetyMarginTokens   int      `json:"safety_margin_tokens"`
	InputAllowanceTokens int      `json:"input_allowance_tokens"`
	RequiredInputTokens  int      `json:"required_input_tokens"`
	DeficitTokens        int      `json:"deficit_tokens"`
	Sources              []Source `json:"sources"`
	LargestSource        Source   `json:"largest_source"`
}

// Budget is the budget arithmetic block of the report.
type Budget struct {
	ContextWindow         int  `json:"context_window"`
	ReserveOutputTokens   int  `json:"reserve_output_tokens"`
	SafetyMarginTokens    int  `json:"safety_margin_tokens"`
	RequestOverheadTokens int  `json:"request_overhead_tokens"`
	InputAllowanceTokens  int  `json:"input_allowance_tokens"`
	BeforeTotalTokens     int  `json:"before_total_tokens"`
	AfterTotalTokens      int  `json:"after_total_tokens"`
	SavedTokens           int  `json:"saved_tokens"`
	RemainingTokens       int  `json:"remaining_tokens"`
	Fits                  bool `json:"fits"`
	CompressionApplied    bool `json:"compression_applied"`
}

// Dispatch records the local-mock generation after a ready gate.
type Dispatch struct {
	Dispatched        bool   `json:"dispatched"`
	Via               string `json:"via"`
	MockResponseID    string `json:"mock_response_id"`
	CompletionTokens  int    `json:"completion_tokens"`
	CompletionPreview string `json:"completion_preview"`
}

// Artifacts records the absolute paths of every produced file.
type Artifacts struct {
	InputJSON     string `json:"input_json"`
	WritebackJSON string `json:"writeback_json"`
	ReportJSON    string `json:"report_json"`
	BudgetPage    string `json:"budget_page"`
	MockFile      string `json:"mock_file"`
}

// Report is the budget-report.json document and the data model for budget.html.
type Report struct {
	RequestID       string           `json:"request_id"`
	Title           string           `json:"title"`
	Status          string           `json:"status"`
	StopCode        string           `json:"stop_code,omitempty"`
	Message         string           `json:"message"`
	Model           ModelConfig      `json:"model"`
	Budget          Budget           `json:"budget"`
	Compression     *Snapshot        `json:"compression_snapshot"`
	OverlimitSource *OverlimitSource `json:"overlimit_source"`
	Dispatch        *Dispatch        `json:"dispatch,omitempty"`
	Artifacts       Artifacts        `json:"artifacts"`
}

// ModelConfig is the report-facing model configuration (field order matches
// the budget report schema: id first).
type ModelConfig struct {
	ID                  string `json:"id"`
	ContextWindow       int    `json:"context_window"`
	ReserveOutputTokens int    `json:"reserve_output_tokens"`
	SafetyMarginTokens  int    `json:"safety_margin_tokens"`
	RequestOverheadTok  int    `json:"request_overhead_tokens"`
}

// Outcome is the planner result consumed by the application layer.
type Outcome struct {
	Report   *Report
	ExitCode int
}

// Exported status values used by the report renderer.
const (
	StatusReady   = "ready"
	StatusStopped = "stopped"
)

// Exported stop codes used by the CLI summary renderer.
const (
	StopCodeHardFloor       = "HARD_CONSTRAINT_FLOOR_EXCEEDED"
	StopCodeBudgetExhausted = "BUDGET_EXHAUSTED_AFTER_COMPRESSION"
)
