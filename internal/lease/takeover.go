package lease

import "time"

// TakeoverRecord is an immutable audit entry written whenever a new executor
// takes over a task whose prior lease expired or was canceled.
type TakeoverRecord struct {
	TaskID        string    `json:"task_id"`
	Sequence      int64     `json:"sequence"`
	FromExecutor  string    `json:"from_executor"`
	ToExecutor    string    `json:"to_executor"`
	FromToken     uint64    `json:"from_fencing_token"`
	ToToken       uint64    `json:"to_fencing_token"`
	PreviousPhase Phase     `json:"previous_phase"`
	Reason        string    `json:"reason"`
	At            time.Time `json:"at"`
}

// Grant is the result of a successful acquisition or renewal.
type Grant struct {
	TaskID       string
	ExecutorID   string
	FencingToken uint64
	ExpiresAt    time.Time
	TookOver     bool
}

// Renewer abstracts lease renewal so failures can be mocked locally.
type Renewer interface {
	Renew(taskID, executorID string, fencingToken uint64, at time.Time) (*Grant, error)
}
