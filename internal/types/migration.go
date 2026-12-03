package types

import "time"

// StepDiff is the simulated state difference for one remaining step.
type StepDiff struct {
	NodeID        string         `json:"nodeId"`
	NodeName      string         `json:"nodeName"`
	CurrentStatus NodeStatus     `json:"currentStatus"`
	Mappable      bool           `json:"mappable"`
	Reason        string         `json:"reason,omitempty"`
	ConfigChanges []ConfigChange `json:"configChanges,omitempty"`
	ManualTaskID  string         `json:"manualTaskId,omitempty"`
}

// InstanceMigration is the per-instance section of a migration simulation.
type InstanceMigration struct {
	InstanceID         string         `json:"instanceId"`
	Status             InstanceStatus `json:"status"`
	BoundVersion       int            `json:"boundVersion"`
	TargetVersion      int            `json:"targetVersion"`
	Strategy           string         `json:"strategy"`
	RemainingStepDiffs []StepDiff     `json:"remainingStepDiffs"`
	UnmappableCount    int            `json:"unmappableCount"`
}

// MigrationSimulation is the full pre-migration report, persisted as JSON.
type MigrationSimulation struct {
	ID            string              `json:"id"`
	WorkflowID    string              `json:"workflowId"`
	FromVersion   int                 `json:"fromVersion"`
	ToVersion     int                 `json:"toVersion"`
	Diff          DefinitionDiff      `json:"diff"`
	Instances     []InstanceMigration `json:"instances"`
	ManualTaskIDs []string            `json:"manualTaskIds"`
	CreatedAt     time.Time           `json:"createdAt"`
	AppliedAt     *time.Time          `json:"appliedAt,omitempty"`
	Applied       bool                `json:"applied"`
}
