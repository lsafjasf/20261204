package recovery

import "time"

// ActionKind 是人工确认后可执行的恢复动作。
type ActionKind string

const (
	ActionRetry    ActionKind = "retry"    // 重试原模型调用
	ActionDegrade  ActionKind = "degrade"  // 降级到备用模型/兜底结果
	ActionRollback ActionKind = "rollback" // 回滚到上一可用版本
)

// ErrorEvent 描述一次模型调用故障。
type ErrorEvent struct {
	Code       string `json:"code"`       // 错误码，如 RATE_LIMIT / TIMEOUT / BAD_OUTPUT
	Message    string `json:"message"`    // 错误信息
	Model      string `json:"model"`      // 出故障的模型
	OccurredAt string `json:"occurredAt"` // RFC3339
}

// AffectedRequest 是受故障影响的请求。
type AffectedRequest struct {
	ID       string `json:"id"`
	Endpoint string `json:"endpoint"`
	Status   string `json:"status"` // failed / degraded / pending
}

// RecoveryStep 是诊断生成的一条候选恢复步骤（只读，确认前不执行）。
type RecoveryStep struct {
	ID          string     `json:"id"`
	Action      ActionKind `json:"action"`
	Title       string     `json:"title"`
	Detail      string     `json:"detail"`
	Risk        string     `json:"risk"`        // low / medium / high
	Verified    bool       `json:"verified"`    // 历史验证过且有效
	Source      string     `json:"source"`      // history-verified / history-unverified / heuristic
	Regression  string     `json:"regression"`  // mock 回归判断结果
	Recommended bool       `json:"recommended"` // 是否优先推荐
}

// Diagnosis 是只读诊断结果。
type Diagnosis struct {
	ID               string            `json:"id"`
	Error            ErrorEvent        `json:"error"`
	AffectedRequests []AffectedRequest `json:"affectedRequests"`
	Steps            []RecoveryStep    `json:"steps"`
	CreatedAt        time.Time         `json:"createdAt"`
}

// Confirmation 是人工确认记录，确认后才允许执行。
type Confirmation struct {
	ID          string     `json:"id"`
	DiagnosisID string     `json:"diagnosisId"`
	StepID      string     `json:"stepId"`
	Action      ActionKind `json:"action"`
	Operator    string     `json:"operator"`
	ConfirmedAt time.Time  `json:"confirmedAt"`
}

// Execution 是一次恢复动作的执行结果。
type Execution struct {
	ID             string     `json:"id"`
	ConfirmationID string     `json:"confirmationId"`
	Action         ActionKind `json:"action"`
	Outcome        string     `json:"outcome"` // succeeded / failed
	Detail         string     `json:"detail"`
	ExecutedAt     time.Time  `json:"executedAt"`
}

// EffectRecord 是步骤完成后的实际效果记录。
type EffectRecord struct {
	ID          string     `json:"id"`
	ExecutionID string     `json:"executionId"`
	ErrorCode   string     `json:"errorCode"`
	Action      ActionKind `json:"action"`
	Effect      string     `json:"effect"` // resolved / partial / failed
	Note        string     `json:"note"`
	RecordedAt  time.Time  `json:"recordedAt"`
}
