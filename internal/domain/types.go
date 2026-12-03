// Package domain holds the core types of the model-to-human takeover flow.
// It depends only on the Go standard library.
package domain

import "time"

// ControlState identifies who currently holds the authority to drive a
// session and therefore who is allowed to perform side effects.
type ControlState string

const (
	// ControlModel means the model is driving and may request side effects.
	ControlModel ControlState = "model"
	// ControlHuman means a human operator has taken over; the model is
	// blocked from executing any side effect.
	ControlHuman ControlState = "human"
)

// ActionStatus is the terminal/transient status of an executed action.
type ActionStatus string

const (
	ActionCompleted ActionStatus = "completed"
	ActionFailed    ActionStatus = "failed"
)

// StepStatus is the lifecycle status of a step that requires approval.
type StepStatus string

const (
	StepPending  StepStatus = "pending"
	StepApproved StepStatus = "approved"
	StepRejected StepStatus = "rejected"
)

// HandoverKind marks the direction of a control transition.
type HandoverKind string

const (
	HandoverTakeover HandoverKind = "takeover"
	HandoverReturn   HandoverKind = "return"
)

// RevalidationStatus reports the outcome of re-validation on return.
type RevalidationStatus string

const (
	RevalidationPassed RevalidationStatus = "passed"
	RevalidationFailed RevalidationStatus = "failed"
)

// CheckStatus is the result of a single re-validation check.
type CheckStatus string

const (
	CheckPass CheckStatus = "pass"
	CheckFail CheckStatus = "fail"
)

// RevalidationCheck is one concrete state/permission assertion performed
// before control is handed back to the model.
type RevalidationCheck struct {
	Name    string      `json:"name"`
	Status  CheckStatus `json:"status"`
	Detail  string      `json:"detail,omitempty"`
	Checked time.Time   `json:"checkedAt"`
}

// RevalidationReport aggregates every check executed during a return.
type RevalidationReport struct {
	SessionID string              `json:"sessionId"`
	Status    RevalidationStatus  `json:"status"`
	Checks    []RevalidationCheck `json:"checks"`
	Generated time.Time           `json:"generatedAt"`
}

// Action is a side-effecting unit of work already attempted by the model.
type Action struct {
	ID        string       `json:"id"`
	SessionID string       `json:"sessionId"`
	Name      string       `json:"name"`
	Summary   string       `json:"summary,omitempty"`
	Status    ActionStatus `json:"status"`
	Actor     string       `json:"actor"`
	Occurred  time.Time    `json:"occurredAt"`
}

// Failure records why an action (or the run as a whole) failed.
type Failure struct {
	ID        string    `json:"id"`
	SessionID string    `json:"sessionId"`
	ActionID  string    `json:"actionId,omitempty"`
	Reason    string    `json:"reason"`
	Detail    string    `json:"detail,omitempty"`
	Occurred  time.Time `json:"occurredAt"`
}

// ApprovalStep is a planned step that must be approved before execution.
type ApprovalStep struct {
	ID        string     `json:"id"`
	SessionID string     `json:"sessionId"`
	Name      string     `json:"name"`
	Detail    string     `json:"detail,omitempty"`
	Risk      string     `json:"risk,omitempty"`
	Status    StepStatus `json:"status"`
	Required  bool       `json:"requiresApproval"`
	Created   time.Time  `json:"createdAt"`
	Decided   *time.Time `json:"decidedAt,omitempty"`
	Decider   string     `json:"decider,omitempty"`
	Comment   string     `json:"comment,omitempty"`
}

// Objective is the current goal the model is pursuing.
type Objective struct {
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Goals       []string `json:"goals,omitempty"`
}

// Plan is the model's plan sourced from a local mock.
type Plan struct {
	Source       string     `json:"source"`
	FetchedAt    time.Time  `json:"fetchedAt"`
	Objective    Objective  `json:"objective"`
	PlannedSteps []PlanStep `json:"plannedSteps"`
}

// PlanStep is a single entry inside the mock plan.
type PlanStep struct {
	Name             string `json:"name"`
	Detail           string `json:"detail,omitempty"`
	RequiresApproval bool   `json:"requiresApproval"`
	Risk             string `json:"risk,omitempty"`
}

// HandoverRecord is an audit entry for every takeover/return transition.
type HandoverRecord struct {
	ID        string              `json:"id"`
	SessionID string              `json:"sessionId"`
	Kind      HandoverKind        `json:"kind"`
	FromState ControlState        `json:"fromState"`
	ToState   ControlState        `json:"toState"`
	Actor     Principal           `json:"actor"`
	Reason    string              `json:"reason,omitempty"`
	At        time.Time           `json:"at"`
	Report    *RevalidationReport `json:"report,omitempty"`
}

// Principal identifies the caller (the model or a human operator).
type Principal struct {
	Role string `json:"role"`
	ID   string `json:"id"`
}

// Session is the aggregate root for one takeover lifecycle.
type Session struct {
	ID         string              `json:"id"`
	Objective  Objective           `json:"objective"`
	Control    ControlState        `json:"controlState"`
	PlanSource string              `json:"planSource"`
	CreatedAt  time.Time           `json:"createdAt"`
	UpdatedAt  time.Time           `json:"updatedAt"`
	TakeoverAt *time.Time          `json:"takeoverAt,omitempty"`
	ReturnedAt *time.Time          `json:"returnedAt,omitempty"`
	HeldBy     *Principal          `json:"heldBy,omitempty"`
	LastReport *RevalidationReport `json:"lastReport,omitempty"`
}
