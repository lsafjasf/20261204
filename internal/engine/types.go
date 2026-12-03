package engine

import (
	"context"
	"time"
)

// Status describes the lifecycle state of a single subtask.
type Status string

const (
	StatusPending   Status = "pending"
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
	StatusCanceled  Status = "canceled"
	// StatusSkipped marks tasks whose dependency chain did not succeed
	// (partial failure or cancellation upstream).
	StatusSkipped Status = "skipped"
	// StatusDeduped marks tasks whose tool+args call was already executed
	// by another task; the result is shared, the call runs only once.
	StatusDeduped Status = "deduped"
)

// TaskSpec is one node of the action plan delivered by the mock planner.
type TaskSpec struct {
	ID   string         `json:"id"`
	Tool string         `json:"tool"`
	Args map[string]any `json:"args,omitempty"`
	Deps []string       `json:"deps,omitempty"`
}

// Plan is the dependency action plan produced by the local mock.
type Plan struct {
	Name  string     `json:"name"`
	Tasks []TaskSpec `json:"tasks"`
}

// Transition is one recorded state change, kept for verifiable auditing.
type Transition struct {
	At     time.Time `json:"at"`
	From   Status    `json:"from"`
	To     Status    `json:"to"`
	Reason string    `json:"reason,omitempty"`
}

// TaskState is the persisted, externally verifiable view of a subtask.
type TaskState struct {
	ID         string         `json:"id"`
	Tool       string         `json:"tool"`
	Args       map[string]any `json:"args,omitempty"`
	Deps       []string       `json:"deps,omitempty"`
	Status     Status         `json:"status"`
	DedupedOf  string         `json:"dedupedOf,omitempty"`
	Result     any            `json:"result,omitempty"`
	Error      string         `json:"error,omitempty"`
	SkipReason string         `json:"skipReason,omitempty"`
	StartedAt  *time.Time     `json:"startedAt,omitempty"`
	FinishedAt *time.Time     `json:"finishedAt,omitempty"`
	History    []Transition   `json:"history"`
}

// Summary is the merged run outcome written to the state directory.
type Summary struct {
	Plan        string            `json:"plan"`
	Status      Status            `json:"status"`
	StartedAt   time.Time         `json:"startedAt"`
	FinishedAt  time.Time         `json:"finishedAt"`
	Results     map[string]any    `json:"results,omitempty"`
	Failed      []string          `json:"failed,omitempty"`
	Canceled    []string          `json:"canceled,omitempty"`
	Skipped     []string          `json:"skipped,omitempty"`
	Deduped     map[string]string `json:"deduped,omitempty"`
	ToolExecNum map[string]int    `json:"toolExecCount,omitempty"`
}

// Executor runs one tool call. The local mock implements it.
type Executor interface {
	// Call executes the tool and returns its response payload.
	Call(ctx context.Context, tool string, args map[string]any) (any, error)
	// ExecCount reports how many real executions happened per tool,
	// which lets callers verify deduplication.
	ExecCount() map[string]int
}
