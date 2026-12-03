package types

import "time"

// InstanceStatus enumerates the lifecycle states of a running instance.
type InstanceStatus string

const (
	StatusRunning   InstanceStatus = "running"
	StatusPaused    InstanceStatus = "paused"
	StatusCompleted InstanceStatus = "completed"
	StatusFailed    InstanceStatus = "failed"
)

// NodeStatus enumerates per-node execution states.
type NodeStatus string

const (
	NodePending   NodeStatus = "pending"
	NodeRunning   NodeStatus = "running"
	NodeSucceeded NodeStatus = "succeeded"
	NodeFailed    NodeStatus = "failed"
)

// NodeState is the runtime state of one node within an instance.
type NodeState struct {
	NodeID     string         `json:"nodeId"`
	Status     NodeStatus     `json:"status"`
	StartedAt  *time.Time     `json:"startedAt,omitempty"`
	FinishedAt *time.Time     `json:"finishedAt,omitempty"`
	Attempts   int            `json:"attempts"`
	Output     map[string]any `json:"output,omitempty"`
	LastError  string         `json:"lastError,omitempty"`
}

// Instance is a running (or finished) execution bound to one definition version.
type Instance struct {
	ID                string               `json:"id"`
	WorkflowID        string               `json:"workflowId"`
	DefinitionVersion int                  `json:"definitionVersion"`
	Status            InstanceStatus       `json:"status"`
	CurrentStep       int                  `json:"currentStep"`
	NodeStates        map[string]NodeState `json:"nodeStates"`
	Input             map[string]any       `json:"input,omitempty"`
	StartedAt         time.Time            `json:"startedAt"`
	UpdatedAt         time.Time            `json:"updatedAt"`
	FinishedAt        *time.Time           `json:"finishedAt,omitempty"`
	LastEventSeq      int64                `json:"lastEventSeq"`
}

// EventType enumerates append-only history event types.
type EventType string

const (
	EventInstanceStarted   EventType = "instance_started"
	EventNodeStarted       EventType = "node_started"
	EventNodeSucceeded     EventType = "node_succeeded"
	EventNodeFailed        EventType = "node_failed"
	EventInstancePaused    EventType = "instance_paused"
	EventInstanceResumed   EventType = "instance_resumed"
	EventInstanceCompleted EventType = "instance_completed"
	EventInstanceFailed    EventType = "instance_failed"
	EventDefinitionCreated EventType = "definition_created"
	EventMigrationPreview  EventType = "migration_preview"
	EventMigrationApplied  EventType = "migration_applied"
	EventManualQueued      EventType = "manual_queued"
	EventManualResolved    EventType = "manual_resolved"
)

// HistoryEvent is an immutable entry in the append-only history log.
type HistoryEvent struct {
	Seq        int64          `json:"seq"`
	At         time.Time      `json:"at"`
	Type       EventType      `json:"type"`
	InstanceID string         `json:"instanceId,omitempty"`
	WorkflowID string         `json:"workflowId,omitempty"`
	Message    string         `json:"message,omitempty"`
	Payload    map[string]any `json:"payload,omitempty"`
}

// ManualStatus enumerates manual-queue task states.
type ManualStatus string

const (
	ManualPending  ManualStatus = "pending"
	ManualResolved ManualStatus = "resolved"
	ManualIgnored  ManualStatus = "ignored"
)

// ManualTask is a step that cannot be mapped automatically during migration.
type ManualTask struct {
	ID         string       `json:"id"`
	InstanceID string       `json:"instanceId"`
	WorkflowID string       `json:"workflowId"`
	NodeID     string       `json:"nodeId"`
	Reason     string       `json:"reason"`
	Detail     string       `json:"detail,omitempty"`
	Status     ManualStatus `json:"status"`
	CreatedAt  time.Time    `json:"createdAt"`
	ResolvedAt *time.Time   `json:"resolvedAt,omitempty"`
	Resolution string       `json:"resolution,omitempty"`
	ResolvedBy string       `json:"resolvedBy,omitempty"`
}
