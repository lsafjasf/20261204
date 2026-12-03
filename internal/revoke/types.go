// Package revoke 实现 AI 附件引用撤销：沿回答、会话、任务三层查找全部引用，
// 撤销后阻止新访问并保留最小审计标识，运行中任务的附件延迟清理，
// 恢复引用必须经本地 mock 授权中心重新授权并记录理由，全过程保留哈希证据链，
// 最小审计标识与延迟清理队列同步到 JSON 文件。仅使用 Go 1.24 标准库。
package revoke

import (
	"errors"
	"time"
)

// Layer 标识引用所在的层：回答 / 会话 / 任务。
type Layer string

const (
	// LayerAnswer 回答（AI 生成的消息）中引用附件。
	LayerAnswer Layer = "answer"
	// LayerSession 会话本身挂载的附件（如会话开场上传）。
	LayerSession Layer = "session"
	// LayerTask 任务输入/产物中引用附件。
	LayerTask Layer = "task"
)

// LayerLabel 返回层的中文展示名。
func LayerLabel(l Layer) string {
	switch l {
	case LayerAnswer:
		return "回答引用"
	case LayerSession:
		return "会话引用"
	case LayerTask:
		return "任务引用"
	default:
		return string(l)
	}
}

// RefState 是单条引用的生命周期状态。
type RefState string

const (
	RefActive   RefState = "active"   // 引用有效，可按授权访问
	RefRevoked  RefState = "revoked"  // 已随附件撤销，新访问被阻止
	RefRestored RefState = "restored" // 经重新授权恢复，持有 mock 授权记录
)

// AttachState 是附件本身的访问/清理状态。
type AttachState string

const (
	AttachAvailable AttachState = "available" // 未撤销
	AttachRevoked   AttachState = "revoked"   // 已撤销：阻止一切新访问
	AttachCleaned   AttachState = "cleaned"   // 延迟清理完成：mock 内容已删除
)

// TaskStatus 是引用附件的任务运行状态。
type TaskStatus string

const (
	TaskRunning   TaskStatus = "running"
	TaskSucceeded TaskStatus = "succeeded"
	TaskFailed    TaskStatus = "failed"
)

// 领域哨兵错误，HTTP 层据此映射状态码。
var (
	ErrInvalidInput      = errors.New("revoke: invalid input")
	ErrNotFound          = errors.New("revoke: entity not found")
	ErrAlreadyRevoked    = errors.New("revoke: attachment already revoked")
	ErrNotRevoked        = errors.New("revoke: reference is not revoked")
	ErrAccessRevoked     = errors.New("revoke: attachment access blocked by revocation")
	ErrAttachmentCleaned = errors.New("revoke: attachment payload has been cleaned")
)

// AccessDeniedError 在撤销后拒绝访问时返回，携带可引用的最小审计标识。
type AccessDeniedError struct {
	Kind         error  `json:"-"`
	AttachmentID string `json:"attachment_id"`
	AuditID      string `json:"audit_id"`
	RefID        string `json:"ref_id,omitempty"`
	Reason       string `json:"reason"`
}

func (e *AccessDeniedError) Error() string {
	if e.Reason != "" {
		return e.Kind.Error() + ": " + e.Reason
	}
	return e.Kind.Error()
}

// Unwrap 支持 errors.Is(err, ErrAccessRevoked) 等判定。
func (e *AccessDeniedError) Unwrap() error { return e.Kind }

// Attachment 是被引用的 AI 附件；审计 JSON 只持久化标识与元数据，不含内容。
type Attachment struct {
	ID        string      `json:"id"`
	Name      string      `json:"name"`
	Kind      string      `json:"kind"`
	Size      int         `json:"size"`
	BlobURI   string      `json:"blob_uri"`
	State     AttachState `json:"state"`
	CreatedAt time.Time   `json:"created_at"`
}

// Session 是 AI 会话，可直接挂载附件。
type Session struct {
	ID            string    `json:"id"`
	Title         string    `json:"title"`
	UserID        string    `json:"user_id"`
	AttachmentIDs []string  `json:"attachment_ids"`
	CreatedAt     time.Time `json:"created_at"`
}

// Answer 是会话中的一条 AI 回答，可在正文/引用块中引用附件。
type Answer struct {
	ID            string    `json:"id"`
	SessionID     string    `json:"session_id"`
	Author        string    `json:"author"`
	Snippet       string    `json:"snippet"`
	AttachmentIDs []string  `json:"attachment_ids"`
	CreatedAt     time.Time `json:"created_at"`
}

// Task 是智能体运行任务，可把附件作为输入或产物引用。
type Task struct {
	ID            string     `json:"id"`
	Title         string     `json:"title"`
	AgentID       string     `json:"agent_id"`
	Status        TaskStatus `json:"status"`
	AttachmentIDs []string   `json:"attachment_ids"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// Reference 是“附件被某层对象引用”的一条边，带独立生命周期状态。
type Reference struct {
	ID           string    `json:"id"`
	AttachmentID string    `json:"attachment_id"`
	Layer        Layer     `json:"layer"`
	SourceID     string    `json:"source_id"`
	SessionID    string    `json:"session_id,omitempty"`
	TaskID       string    `json:"task_id,omitempty"`
	Context      string    `json:"context"`
	State        RefState  `json:"state"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// RevokeInput 是撤销请求参数。
type RevokeInput struct {
	Operator string `json:"operator"`
	Reason   string `json:"reason"`
}

// ReauthInput 是恢复引用请求参数；理由由本地 mock 授权中心生成，
// Hint 仅作为操作员补充上下文参与 mock 生成。
type ReauthInput struct {
	RequestedBy string `json:"requested_by"`
	Hint        string `json:"hint"`
}

// ReadOptions 描述一次附件读取的授权上下文。
type ReadOptions struct {
	// ViaRefID 表示调用方持有的某条引用标识；仅当该引用已重新授权恢复时放行。
	ViaRefID string
	Caller   string
}

// Content 是一次成功读取返回的 mock 附件内容。
type Content struct {
	Attachment    *Attachment `json:"attachment"`
	BlobURI       string      `json:"blob_uri"`
	Content       string      `json:"content"`
	AuthorizedVia string      `json:"authorized_via,omitempty"`
}
