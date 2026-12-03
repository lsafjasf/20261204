// Package model 定义路由、交接与切换记录的核心领域类型。
package model

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

// Task 是路由层需要处理的任务。
type Task struct {
	ID                  string                 `json:"id"`
	Type                string                 `json:"type"`
	Title               string                 `json:"title,omitempty"`
	RequiredPermissions []string               `json:"required_permissions,omitempty"`
	MaxCost             float64                `json:"max_cost,omitempty"`
	Payload             map[string]interface{} `json:"payload,omitempty"`
}

// CapabilitySample 是本地 mock 提供的单个执行者在某任务类型上的能力样本。
type CapabilitySample struct {
	TaskType     string  `json:"task_type"`
	SampleCount  int     `json:"sample_count"`
	SuccessRate  float64 `json:"success_rate"`
	AvgLatencyMS int     `json:"avg_latency_ms"`
	CostPerRun   float64 `json:"cost_per_run"`
	Note         string  `json:"note,omitempty"`
}

// Agent 是可被路由选择的执行者（智能体）。
type Agent struct {
	ID          string             `json:"id"`
	Name        string             `json:"name"`
	Role        string             `json:"role,omitempty"`
	Description string             `json:"description,omitempty"`
	Permissions []string           `json:"permissions"`
	HealthScore float64            `json:"health_score"`
	Status      string             `json:"status"`
	Samples     []CapabilitySample `json:"samples"`
}

// TaskTypeCatalog 描述一类任务的默认权限要求。
type TaskTypeCatalog struct {
	Type                string   `json:"type"`
	Title               string   `json:"title"`
	RequiredPermissions []string `json:"required_permissions"`
	Description         string   `json:"description,omitempty"`
}

// MockSnapshot 是本地 mock 能力样本的完整快照。
type MockSnapshot struct {
	Source      string            `json:"source"`
	GeneratedAt time.Time         `json:"generated_at"`
	TaskTypes   []TaskTypeCatalog `json:"task_types"`
	Agents      []Agent           `json:"agents"`
}

// UnfinishedAction 是切换时必须转交的未完成动作。
// SideEffectKey 非空时表示该动作会产生外部副作用，需要租约互斥。
type UnfinishedAction struct {
	ID            string                 `json:"id"`
	TaskID        string                 `json:"task_id,omitempty"`
	Title         string                 `json:"title"`
	Kind          string                 `json:"kind,omitempty"`
	SideEffectKey string                 `json:"side_effect_key,omitempty"`
	Status        string                 `json:"status"`
	Progress      float64                `json:"progress"`
	Detail        string                 `json:"detail,omitempty"`
	Payload       map[string]interface{} `json:"payload,omitempty"`
	OwnerAgentID  string                 `json:"owner_agent_id,omitempty"`
	TransferID    string                 `json:"transfer_record_id,omitempty"`
	CreatedAt     time.Time              `json:"created_at,omitempty"`
	UpdatedAt     time.Time              `json:"updated_at,omitempty"`
}

// HandoffContext 是切换执行者时传递的结构化上下文与检查点。
type HandoffContext struct {
	TaskID     string                 `json:"task_id"`
	TaskType   string                 `json:"task_type"`
	Phase      string                 `json:"phase,omitempty"`
	Checkpoint map[string]interface{} `json:"checkpoint,omitempty"`
	Variables  map[string]interface{} `json:"variables,omitempty"`
	Notes      string                 `json:"notes,omitempty"`
}

// SwitchReason 保留代理切换原因（代码 + 人类可读明细）。
type SwitchReason struct {
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
}

// SideEffectLease 记录切换后某副作用键的归属与单调递增的栅栏令牌。
type SideEffectLease struct {
	Key          string    `json:"key"`
	OwnerAgentID string    `json:"owner_agent_id"`
	FencingToken int64     `json:"fencing_token"`
	Status       string    `json:"status"`
	AcquiredAt   time.Time `json:"acquired_at"`
}

// Receipt 是切换记录的回执，携带可独立校验的内容摘要。
type Receipt struct {
	ReceiptID string    `json:"receipt_id"`
	RecordID  string    `json:"record_id"`
	Algorithm string    `json:"algorithm"`
	Checksum  string    `json:"checksum"`
	IssuedAt  time.Time `json:"issued_at"`
	Actor     string    `json:"actor,omitempty"`
}

// ScoreWeights 是路由四个维度的权重。
type ScoreWeights struct {
	Capability float64 `json:"capability"`
	Permission float64 `json:"permission"`
	Cost       float64 `json:"cost"`
	Health     float64 `json:"health"`
}

// CandidateScore 是单个执行者在一次路由中的评分明细。
type CandidateScore struct {
	AgentID          string  `json:"agent_id"`
	AgentName        string  `json:"agent_name"`
	Eligible         bool    `json:"eligible"`
	IneligibleReason string  `json:"ineligible_reason,omitempty"`
	CapabilityScore  float64 `json:"capability_score"`
	PermissionScore  float64 `json:"permission_score"`
	CostScore        float64 `json:"cost_score"`
	HealthScore      float64 `json:"health_score"`
	TotalScore       float64 `json:"total_score"`
	SampleCount      int     `json:"sample_count,omitempty"`
	SuccessRate      float64 `json:"success_rate,omitempty"`
	AvgLatencyMS     int     `json:"avg_latency_ms,omitempty"`
	CostPerRun       float64 `json:"cost_per_run,omitempty"`
	Health           float64 `json:"health,omitempty"`
}

// RoutingDecision 是路由层的可持久化决策结果。
type RoutingDecision struct {
	TaskID          string           `json:"task_id"`
	TaskType        string           `json:"task_type"`
	SelectedAgentID string           `json:"selected_agent_id"`
	Weights         ScoreWeights     `json:"weights"`
	Candidates      []CandidateScore `json:"candidates"`
	MockSource      string           `json:"mock_source"`
}

// SwitchRecord 是一次代理切换的完整记录，也是切换页落地展示的带回执记录。
type SwitchRecord struct {
	ID                string             `json:"id"`
	Receipt           *Receipt           `json:"receipt,omitempty"`
	Status            string             `json:"status"`
	Task              Task               `json:"task"`
	FromAgentID       string             `json:"from_agent_id"`
	ToAgentID         string             `json:"to_agent_id"`
	Reason            SwitchReason       `json:"switch_reason"`
	Context           HandoffContext     `json:"handoff_context"`
	UnfinishedActions []UnfinishedAction `json:"unfinished_actions"`
	SideEffects       []SideEffectLease  `json:"side_effects"`
	Routing           *RoutingDecision   `json:"routing,omitempty"`
	CreatedAt         time.Time          `json:"created_at"`
	CompletedAt       time.Time          `json:"completed_at,omitempty"`
}

// ContentChecksum 计算除回执自身外记录内容的 SHA-256 摘要。
func (r *SwitchRecord) ContentChecksum() string {
	payload := *r
	payload.Receipt = nil
	b, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// VerifyReceipt 校验回执编号绑定与内容摘要是否一致。
func (r *SwitchRecord) VerifyReceipt() bool {
	if r.Receipt == nil || r.Receipt.Algorithm != "sha256" {
		return false
	}
	return r.Receipt.RecordID == r.ID && r.Receipt.Checksum == r.ContentChecksum()
}
