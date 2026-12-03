package store

import (
	"time"
)

// CallStatus 是不可逆调用的落盘状态。
type CallStatus string

const (
	CallInFlight  CallStatus = "in_flight"
	CallSucceeded CallStatus = "succeeded"
	CallFailed    CallStatus = "failed"
)

// IrreversibleCallRecord 记录每一次已经发出的不可逆调用。
type IrreversibleCallRecord struct {
	ID          string     `json:"id"`
	TaskID      string     `json:"task_id"`
	StepName    string     `json:"step_name"`
	ToolName    string     `json:"tool_name"`
	Input       any        `json:"input,omitempty"`
	Output      any        `json:"output,omitempty"`
	Status      CallStatus `json:"status"`
	Error       string     `json:"error,omitempty"`
	StartedAt   time.Time  `json:"started_at"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
	ReconcileID string     `json:"reconciliation_id,omitempty"`
}

// ReconcileState 是对账状态。
type ReconcileState string

const (
	ReconcilePending  ReconcileState = "pending"
	ReconcileResolved ReconcileState = "resolved"
)

// ReconciliationRecord 记录取消时仍在途的不可逆调用，
// 必须等待真实结果后对账，不能假装取消。
type ReconciliationRecord struct {
	ID         string         `json:"id"`
	TaskID     string         `json:"task_id"`
	CallID     string         `json:"call_id"`
	ToolName   string         `json:"tool_name"`
	State      ReconcileState `json:"state"`
	Outcome    string         `json:"outcome,omitempty"`
	Note       string         `json:"note,omitempty"`
	CreatedAt  time.Time      `json:"created_at"`
	ResolvedAt *time.Time     `json:"resolved_at,omitempty"`
}

type CallStore struct {
	file *JSONFile[IrreversibleCallRecord]
}

func NewCallStore(path string) *CallStore {
	return &CallStore{file: NewJSONFile[IrreversibleCallRecord](path)}
}

func (s *CallStore) Append(rec IrreversibleCallRecord) error {
	return s.file.Append(rec)
}

func (s *CallStore) Update(rec IrreversibleCallRecord) error {
	return s.file.Update(rec.ID, rec, func(r IrreversibleCallRecord) string { return r.ID })
}

func (s *CallStore) List() ([]IrreversibleCallRecord, error) {
	return s.file.List()
}

type ReconciliationStore struct {
	file *JSONFile[ReconciliationRecord]
}

func NewReconciliationStore(path string) *ReconciliationStore {
	return &ReconciliationStore{file: NewJSONFile[ReconciliationRecord](path)}
}

func (s *ReconciliationStore) Append(rec ReconciliationRecord) error {
	return s.file.Append(rec)
}

func (s *ReconciliationStore) Update(rec ReconciliationRecord) error {
	return s.file.Update(rec.ID, rec, func(r ReconciliationRecord) string { return r.ID })
}

func (s *ReconciliationStore) List() ([]ReconciliationRecord, error) {
	return s.file.List()
}
