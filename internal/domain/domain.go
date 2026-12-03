package domain

import "time"

// Sample 是一条历史请求样例，来源由 Source 标注，保证可追溯。
type Sample struct {
	ID         string  `json:"id"`
	Source     string  `json:"source"`
	Tenant     string  `json:"tenant,omitempty"`
	Difficulty string  `json:"difficulty"` // easy / medium / hard
	MaxLatency int64   `json:"maxLatencyMs"`
	MaxCost    float64 `json:"maxCostUsd"`
	TokensIn   int64   `json:"tokensIn"`
	TokensOut  int64   `json:"tokensOut"`
	RecordedAt string  `json:"recordedAt"`
}

// ModelInfo 描述一个可路由模型。价格单位为美元/百万 token。
type ModelInfo struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Vendor        string  `json:"vendor"`
	BasePassRate  float64 `json:"basePassRate"` // 0..1，mock 的基础通过率
	BaseLatencyMs int64   `json:"baseLatencyMs"`
	PriceInPerM   float64 `json:"priceInPerMUsd"`
	PriceOutPerM  float64 `json:"priceOutPerMUsd"`
}

// EvaluateResult 是本地 mock 对单次请求/模型评估的结果。
type EvaluateResult struct {
	ModelID    string  `json:"modelId"`
	SampleID   string  `json:"sampleId"`
	Passed     bool    `json:"passed"`
	PassRate   float64 `json:"passRate"`
	LatencyMs  int64   `json:"latencyMs"`
	CostUsd    float64 `json:"costUsd"`
	MockSource string  `json:"mockSource"`
}

// Thresholds 是管理员可调的质量/成本/延迟阈值。
type Thresholds struct {
	MinPassRate float64 `json:"minPassRate"`
	MaxLatency  int64   `json:"maxLatencyMs"`
	MaxCost     float64 `json:"maxCostUsd"`
}

// StrategyKind 为路由策略类型。
type StrategyKind string

const (
	KindQuality StrategyKind = "quality"
	KindCost    StrategyKind = "cost"
	KindLatency StrategyKind = "latency"
)

// StrategyStatus 为策略生命周期状态。
type StrategyStatus string

const (
	StatusShadow   StrategyStatus = "shadow"
	StatusActive   StrategyStatus = "active"
	StatusArchived StrategyStatus = "archived"
)

// Strategy 是一条可维护的路由策略。
type Strategy struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Kind       StrategyKind   `json:"kind"`
	Status     StrategyStatus `json:"status"`
	Thresholds Thresholds     `json:"thresholds"`
	CreatedAt  time.Time      `json:"createdAt"`
	UpdatedAt  time.Time      `json:"updatedAt"`
	Revision   int            `json:"revision"`
	Note       string         `json:"note,omitempty"`
}

// CanEditActive 报告该策略当前是否允许编辑阈值（生产策略只允许影子后晋升）。
func (s *Strategy) CanEditActive() bool { return s.Status == StatusShadow }

// Provenance 记录任何产出（快照/影子结果）的数据来源，保证可追溯。
type Provenance struct {
	GeneratedAt   time.Time `json:"generatedAt"`
	Host          string    `json:"host"`
	AppVersion    string    `json:"appVersion"`
	SampleSet     string    `json:"sampleSet"`
	SampleCount   int       `json:"sampleCount"`
	SampleSource  string    `json:"sampleSource"`
	MockSource    string    `json:"mockSource"`
	StrategyID    string    `json:"strategyId"`
	StrategyRev   int       `json:"strategyRevision"`
	EngineVersion string    `json:"engineVersion"`
}

// Decision 是单条样例在某策略下的路由决策。
type Decision struct {
	SampleID      string           `json:"sampleId"`
	SelectedModel string           `json:"selectedModel,omitempty"`
	EligibleCount int              `json:"eligibleCount"`
	AllResults    []EvaluateResult `json:"allResults"`
	Passed        bool             `json:"passed"`
	LatencyMs     int64            `json:"latencyMs"`
	CostUsd       float64          `json:"costUsd"`
	Thresholds    Thresholds       `json:"thresholds"`
	Violations    []string         `json:"violations"`
	NoEligible    bool             `json:"noEligible"`
}

// Metrics 是聚合指标。
type Metrics struct {
	Requests     int            `json:"requests"`
	Passed       int            `json:"passed"`
	PassRate     float64        `json:"passRate"`
	AvgLatencyMs float64        `json:"avgLatencyMs"`
	P95LatencyMs int64          `json:"p95LatencyMs"`
	TotalCostUsd float64        `json:"totalCostUsd"`
	AvgCostUsd   float64        `json:"avgCostUsd"`
	NoEligible   int            `json:"noEligible"`
	ModelUsage   map[string]int `json:"modelUsage"`
}

// StrategyReport 是单策略回放报告。
type StrategyReport struct {
	Strategy Strategy `json:"strategy"`
	Metrics  Metrics  `json:"metrics"`
}

// Snapshot 是一次模拟快照，连同来源写入 JSON 文件。
type Snapshot struct {
	ID         string                `json:"id"`
	CreatedAt  time.Time             `json:"createdAt"`
	Provenance Provenance            `json:"provenance"`
	Reports    []StrategyReport      `json:"reports"`
	Decisions  map[string][]Decision `json:"decisionsByStrategy"`
	Notes      string                `json:"notes,omitempty"`
}

// ShadowResult 是新策略影子运行结果，不改变生产流量。
type ShadowResult struct {
	ID            string          `json:"id"`
	StrategyID    string          `json:"strategyId"`
	StrategyRev   int             `json:"strategyRevision"`
	Status        StrategyStatus  `json:"status"`
	CreatedAt     time.Time       `json:"createdAt"`
	Provenance    Provenance      `json:"provenance"`
	ShadowReport  StrategyReport  `json:"shadowReport"`
	ActiveReport  *StrategyReport `json:"activeReport,omitempty"`
	PromotionHint string          `json:"promotionHint,omitempty"`
	Promoted      bool            `json:"promoted"`
	PromotedAt    *time.Time      `json:"promotedAt,omitempty"`
}
