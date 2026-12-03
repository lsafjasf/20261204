package memoryscope

import (
	"errors"
	"time"
)

// Scope 标识记忆的作用域。三类作用域彼此隔离，拥有各自的有效期上限。
type Scope string

const (
	// ScopePreference 用户偏好，跨任务长期有效。
	ScopePreference Scope = "preference"
	// ScopeTaskFact 任务事实，与具体项目/任务绑定。
	ScopeTaskFact Scope = "task_fact"
	// ScopeTempContext 临时上下文，只在很短的时间窗内有效。
	ScopeTempContext Scope = "temp_context"
)

// Valid 判断作用域是否为系统支持的三种之一。
func (s Scope) Valid() bool {
	switch s {
	case ScopePreference, ScopeTaskFact, ScopeTempContext:
		return true
	default:
		return false
	}
}

// Memory 是通过校验后入库的记忆条目。
type Memory struct {
	ID           string    `json:"id"`
	ProjectID    string    `json:"project_id"`
	Scope        Scope     `json:"scope"`
	Key          string    `json:"key"`
	Value        string    `json:"value"`
	CreatedAt    time.Time `json:"created_at"`
	ExpiresAt    time.Time `json:"expires_at"`
	Revoked      bool      `json:"revoked"`
	RevokeReason string    `json:"revoke_reason,omitempty"`
	Source       string    `json:"source,omitempty"`
}

// ExpiredAt 判断记忆在给定时刻是否已过期。
func (m Memory) ExpiredAt(now time.Time) bool {
	return !m.ExpiresAt.IsZero() && !now.Before(m.ExpiresAt)
}

// UsableAt 判断记忆在给定时刻是否仍可参与回答：未撤销且未过期。
func (m Memory) UsableAt(now time.Time) bool {
	return !m.Revoked && !m.ExpiredAt(now)
}

// Candidate 是来自本地 mock 的候选记忆，尚未经过写入前校验。
// Erroneous 标记为 true 表示该候选内容有误，必须拒绝入库。
type Candidate struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Scope     Scope  `json:"scope"`
	Key       string `json:"key"`
	Value     string `json:"value"`
	TTLMillis int64  `json:"ttl_millis"`
	// ExpiresAt 非零时表示候选已带固定过期时刻（mock 可借此构造过期候选）；
	// 为零时由服务按 TTLMillis 在写入时刻计算。
	ExpiresAt time.Time `json:"expires_at,omitempty"`
	Erroneous bool      `json:"erroneous"`
	Issue     string    `json:"issue,omitempty"`
	Source    string    `json:"source,omitempty"`
}

// Grant 是跨项目召回记忆所需的显式授权。
// 授权 TargetProject 访问 SourceProject 的记忆；过期或撤销后立即失效。
type Grant struct {
	ID            string    `json:"id"`
	SourceProject string    `json:"source_project"`
	TargetProject string    `json:"target_project"`
	GrantedAt     time.Time `json:"granted_at"`
	ExpiresAt     time.Time `json:"expires_at"`
	Revoked       bool      `json:"revoked"`
	Reason        string    `json:"reason,omitempty"`
}

// ActiveAt 判断授权在给定时刻是否仍然有效。
func (g Grant) ActiveAt(now time.Time) bool {
	if g.Revoked {
		return false
	}
	return g.ExpiresAt.IsZero() || now.Before(g.ExpiresAt)
}

// UsageRecord 记录一次被召回并实际用于回答的记忆。
type UsageRecord struct {
	ID            string    `json:"id"`
	MemoryID      string    `json:"memory_id"`
	Scope         Scope     `json:"scope"`
	OwnerProject  string    `json:"owner_project"`
	CallerProject string    `json:"caller_project"`
	CrossProject  bool      `json:"cross_project"`
	GrantID       string    `json:"grant_id,omitempty"`
	UsedAt        time.Time `json:"used_at"`
	Context       string    `json:"context,omitempty"`
}

var (
	// ErrInvalidScope 作用域不在支持的三种之内。
	ErrInvalidScope = errors.New("invalid memory scope")
	// ErrTTLExceeded 候选声明的有效期超过该作用域允许的上限。
	ErrTTLExceeded = errors.New("ttl exceeds scope maximum")
	// ErrTTLNonPositive 候选声明的有效期不是正数。
	ErrTTLNonPositive = errors.New("ttl must be positive")
	// ErrCandidateExpired 候选在写入时刻已经过期。
	ErrCandidateExpired = errors.New("candidate already expired")
	// ErrErroneousCandidate 候选被标记为内容错误，禁止入库。
	ErrErroneousCandidate = errors.New("erroneous candidate rejected")
	// ErrMissingField 候选缺少必填字段。
	ErrMissingField = errors.New("missing required field")
	// ErrNotFound 目标记忆或授权不存在。
	ErrNotFound = errors.New("not found")
	// ErrGrantRequired 跨项目召回缺少有效授权。
	ErrGrantRequired = errors.New("cross-project recall requires an active grant")
)
