// Package task models long-running multi-step tasks and the executor that
// drives them under lease protection.
package task

import (
	"errors"
	"time"
)

// StepState is the state of an individual step.
type StepState string

const (
	StepPending   StepState = "pending"
	StepRunning   StepState = "running"
	StepSucceeded StepState = "succeeded"
	StepFailed    StepState = "failed"
	StepCanceled  StepState = "canceled"
)

// Status is the lifecycle status of a task.
type Status string

const (
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
	StatusCanceled  Status = "canceled"
)

// Step is one unit of task work.
type Step struct {
	Name         string    `json:"name"`
	State        StepState `json:"state"`
	FencingToken uint64    `json:"fencing_token,omitempty"`
	StartedAt    time.Time `json:"started_at,omitempty"`
	FinishedAt   time.Time `json:"finished_at,omitempty"`
	Error        string    `json:"error,omitempty"`
}

// Task is the persisted task document.
type Task struct {
	Version       int64     `json:"version"`
	ID            string    `json:"id"`
	Status        Status    `json:"status"`
	Steps         []Step    `json:"steps"`
	CurrentStep   int       `json:"current_step"`
	ExecutorID    string    `json:"executor_id,omitempty"`
	FencingToken  uint64    `json:"fencing_token,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
	CanceledAt    time.Time `json:"canceled_at,omitempty"`
	FailureReason string    `json:"failure_reason,omitempty"`
}

// Sentinel errors for task operations.
var (
	// ErrTaskNotFound means the task id is unknown.
	ErrTaskNotFound = errors.New("task: not found")
	// ErrTaskNotActive means the task cannot accept step transitions.
	ErrTaskNotActive = errors.New("task: task is not active")
	// ErrStepConflict means the requested step transition is illegal.
	ErrStepConflict = errors.New("task: illegal step transition")
)

// PendingSteps returns indexes of steps that have not started.
func (t *Task) PendingSteps() []int {
	out := make([]int, 0, len(t.Steps))
	for i := range t.Steps {
		if t.Steps[i].State == StepPending {
			out = append(out, i)
		}
	}
	return out
}
