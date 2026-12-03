package escalation

import (
	"context"
	"errors"
	"time"
)

// Status 是提权申请的生命周期状态。
type Status string

const (
	// StatusPending 待审批。
	StatusPending Status = "pending"
	// StatusApproved 审批通过，任务级授权已由本地 mock 下发。
	StatusApproved Status = "approved"
	// StatusRejected 审批拒绝。
	StatusRejected Status = "rejected"
)

// 领域错误，HTTP 层据此映射状态码。
var (
	ErrInvalidRequest = errors.New("escalation: invalid escalation request")
	ErrNotFound       = errors.New("escalation: request not found")
	ErrNotPending     = errors.New("escalation: request is not pending")
	ErrDenied         = errors.New("escalation: permission denied by mock authority")
)

// 回收触发方式与授权状态常量。
const (
	TriggerTaskEnd   = "task_end"
	TriggerTTLExpiry = "ttl_expiry"
	TriggerManual    = "manual"

	GrantStatusActive   = "active"
	GrantStatusRevoked  = "revoked"
	GrantStatusExpired  = "expired"
	GrantStatusFailed   = "revoke_failed"
	RevokeResultSuccess = "success"
	RevokeResultPartial = "partial"
)

// TargetAction 描述智能体试图执行的目标动作。
type TargetAction struct {
	// ID 动作标识，例如 protected.read。
	ID string `json:"id"`
	// Description 目标动作的中文说明。
	Description string `json:"description"`
}

// Scope 是申请的必要范围，按最小权限原则枚举资源与操作。
type Scope struct {
	// ResourceType 资源类型，例如 mock-fs / mock-vault / mock-api。
	ResourceType string `json:"resource_type"`
	// Resources 必要资源的完整标识（URI），只包含本次任务必需的集合。
	Resources []string `json:"resources"`
	// Operations 必要操作，例如 ["read"]。
	Operations []string `json:"operations"`
}

// ReasonEntry 是一条申请理由；重复申请合并时会追加新的理由并全部保留。
type ReasonEntry struct {
	Reason string    `json:"reason"`
	Source string    `json:"source"`
	At     time.Time `json:"at"`
}

// ReviewDecision 是审批人给出的结论。
type ReviewDecision struct {
	Approved  bool      `json:"approved"`
	DecidedBy string    `json:"decided_by"`
	Note      string    `json:"note"`
	At        time.Time `json:"at"`
}

// EscalationRequest 是一份提权申请，覆盖目标动作、必要范围与最短期限。
type EscalationRequest struct {
	ID      string       `json:"id"`
	TaskID  string       `json:"task_id"`
	AgentID string       `json:"agent_id"`
	Action  TargetAction `json:"action"`
	Scope   Scope        `json:"scope"`
	// MinDuration 最短期限（内部以 Duration 保存）。
	MinDuration time.Duration `json:"-"`
	// MinDurationText 最短期限的标准库解析文本，例如 "10m"。
	MinDurationText string        `json:"min_duration"`
	Reasons         []ReasonEntry `json:"reasons"`
	Status          Status        `json:"status"`
	// MergeCount 被合并的重复申请次数。
	MergeCount int             `json:"merge_count"`
	DedupKey   string          `json:"dedup_key"`
	CreatedAt  time.Time       `json:"created_at"`
	UpdatedAt  time.Time       `json:"updated_at"`
	Decision   *ReviewDecision `json:"decision,omitempty"`
	// GrantID 审批通过后本地 mock 下发的任务级授权 ID。
	GrantID string `json:"grant_id,omitempty"`

	// decisionSignal 在审批结论产生时关闭，供智能体等待。
	decisionSignal chan struct{} `json:"-"`
}

// Wait 阻塞直到审批结论产生，或 ctx 被取消。
func (r *EscalationRequest) Wait(ctx context.Context) error {
	select {
	case <-r.decisionSignal:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (r *EscalationRequest) signalDecision() {
	close(r.decisionSignal)
}

// Clone 返回深拷贝，供 HTTP 层与测试在服务锁外安全序列化。
func (r *EscalationRequest) Clone() *EscalationRequest {
	if r == nil {
		return nil
	}
	cp := *r
	cp.Scope = CloneScope(r.Scope)
	cp.Reasons = append([]ReasonEntry(nil), r.Reasons...)
	if r.Decision != nil {
		decision := *r.Decision
		cp.Decision = &decision
	}
	cp.decisionSignal = nil
	return &cp
}

// CloneScope 返回 Scope 的深拷贝。
func CloneScope(s Scope) Scope {
	cp := s
	cp.Resources = append([]string(nil), s.Resources...)
	cp.Operations = append([]string(nil), s.Operations...)
	return cp
}
