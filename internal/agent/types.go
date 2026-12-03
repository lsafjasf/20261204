package agent

import (
	"context"
	"errors"
	"time"
)

var (
	// ErrTaskCanceled 是任务被主动取消时 context 的 Cause。
	ErrTaskCanceled = errors.New("任务已取消")
	// ErrNoCheckpoint 表示恢复时找不到任何检查点。
	ErrNoCheckpoint = errors.New("没有可恢复的检查点")
	// ErrNothingToResume 表示最后检查点之后没有待执行步骤。
	ErrNothingToResume = errors.New("最后检查点之后没有待恢复的步骤")
)

// TaskState 是任务级状态。
type TaskState string

const (
	StateQueued    TaskState = "queued"
	StateRunning   TaskState = "running"
	StateCompleted TaskState = "completed"
	StateCanceled  TaskState = "canceled"
	StateFailed    TaskState = "failed"
)

// StepState 是步骤级状态。
type StepState string

const (
	StepPending   StepState = "pending"
	StepRunning   StepState = "running"
	StepCompleted StepState = "completed"
	StepCanceled  StepState = "canceled"
	StepSkipped   StepState = "skipped"
	StepFailed    StepState = "failed"
)

// Task 是智能体任务，步骤按顺序排队执行。
type Task struct {
	ID    string `json:"id"`
	Steps []Step `json:"steps"`
}

// Step 描述一个排队步骤：普通函数、单工具调用或并行工具批处理。
type Step struct {
	Name     string
	Run      func(ctx context.Context) error
	Tool     Tool
	Input    any
	Parallel []ToolCall
}

// ToolCall 是一次工具调用。
type ToolCall struct {
	Tool  Tool
	Input any
}

// Tool 是智能体可调用的工具。Irreversible 返回 true 时，
// 已发出的调用不受取消信号影响，必须等待结果并进入对账。
type Tool interface {
	Name() string
	Irreversible() bool
	Execute(ctx context.Context, input any) (any, error)
}

// StepResult 是步骤执行结果，会进入检查点。
type StepResult struct {
	Index      int       `json:"index"`
	Name       string    `json:"name"`
	State      StepState `json:"state"`
	Output     any       `json:"output,omitempty"`
	Err        string    `json:"error,omitempty"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
}

// CancelResult 是一次取消的完整结果，可随检查点恢复。
type CancelResult struct {
	CanceledAt           time.Time `json:"canceled_at"`
	Cause                string    `json:"cause"`
	QueuedSkipped        []string  `json:"queued_skipped,omitempty"`
	InFlightIrreversible []string  `json:"in_flight_irreversible,omitempty"`
	ReconciliationIDs    []string  `json:"reconciliation_ids,omitempty"`
}

// Checkpoint 是可恢复检查点，本地 mock 存储只保留最后一份。
type Checkpoint struct {
	TaskID                string         `json:"task_id"`
	LastCompletedIndex    int            `json:"last_completed_index"`
	State                 TaskState      `json:"state"`
	Completed             []StepResult   `json:"completed_steps"`
	Cancel                *CancelResult  `json:"cancel,omitempty"`
	CancelHistory         []CancelResult `json:"cancel_history,omitempty"`
	PendingReconciliation int            `json:"pending_reconciliation"`
	UpdatedAt             time.Time      `json:"updated_at"`
}

// ReconciliationIDs 返回检查点里已知的全部对账记录 ID。
func (c *Checkpoint) ReconciliationIDs() []string {
	var ids []string
	if c.Cancel != nil {
		ids = append(ids, c.Cancel.ReconciliationIDs...)
	}
	for _, cr := range c.CancelHistory {
		ids = append(ids, cr.ReconciliationIDs...)
	}
	return ids
}
