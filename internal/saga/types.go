package saga

import "time"

// StepStatus records how far a planned step got.
type StepStatus string

const (
	StatusCompleted StepStatus = "completed"
	StatusFailed    StepStatus = "failed"
	StatusSkipped   StepStatus = "skipped" // never reached because an earlier step failed
)

// Reversibility describes who can undo a completed step.
type Reversibility string

const (
	Reversible   Reversibility = "reversible"   // an automated compensation action exists
	Irreversible Reversibility = "irreversible" // only a human can resolve it
)

// Step is one planned tool invocation.
type Step struct {
	ID             string         `json:"id"`
	Tool           string         `json:"tool"`
	Description    string         `json:"description"`
	Args           map[string]any `json:"args"`
	IdempotencyKey string         `json:"idempotencyKey"` // original key used on the forward call
	Reversibility  Reversibility  `json:"reversibility"`
	// CompensateTool is only set for reversible steps.
	CompensateTool string `json:"compensateTool,omitempty"`
}

// StepResult is the observed outcome of a step during forward execution.
type StepResult struct {
	Step      Step       `json:"step"`
	Status    StepStatus `json:"status"`
	StartedAt time.Time  `json:"startedAt"`
	EndedAt   time.Time  `json:"endedAt"`
	Error     string     `json:"error,omitempty"`
}

// FailureLink keeps one hop of the original failing chain intact.
type FailureLink struct {
	StepID         string         `json:"stepId"`
	Tool           string         `json:"tool"`
	IdempotencyKey string         `json:"idempotencyKey"`
	AttemptedArgs  map[string]any `json:"attemptedArgs"`
	Error          string         `json:"error"`
}

// CompAction is an automated, reversible compensation generated after a failure.
// It always carries a brand-new idempotency key; the original key is retained
// separately so the failed chain is never replayed.
type CompAction struct {
	StepID                 string         `json:"stepId"`
	Tool                   string         `json:"tool"` // the compensating tool
	OriginalTool           string         `json:"originalTool"`
	OriginalIdempotencyKey string         `json:"originalIdempotencyKey"`
	CompensationKey        string         `json:"compensationKey"` // new key
	Args                   map[string]any `json:"args"`
	Status                 string         `json:"status"` // pending | compensated | duplicate-skipped | error
	Error                  string         `json:"error,omitempty"`
	ExecutedAt             *time.Time     `json:"executedAt,omitempty"`
}

// ManualItem is a completed but irreversible step that needs a human.
type ManualItem struct {
	StepID                 string     `json:"stepId"`
	Tool                   string     `json:"tool"`
	Description            string     `json:"description"`
	OriginalIdempotencyKey string     `json:"originalIdempotencyKey"`
	Advice                 string     `json:"advice"`
	Status                 string     `json:"status"` // open | resolved | ignored
	ResolvedNote           string     `json:"resolvedNote,omitempty"`
	UpdatedAt              *time.Time `json:"updatedAt,omitempty"`
}

// Plan is the full compensation plan persisted as JSON.
type Plan struct {
	ID             string        `json:"id"`
	PlanName       string        `json:"planName"`
	CreatedAt      time.Time     `json:"createdAt"`
	ForwardResults []StepResult  `json:"forwardResults"`
	FailureChain   []FailureLink `json:"failureChain"`
	Compensations  []CompAction  `json:"compensations"`
	ManualItems    []ManualItem  `json:"manualItems"`
}
