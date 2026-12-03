// Package types defines the core workflow domain model.
package types

import "time"

// Node is a single step in a workflow definition.
type Node struct {
	ID          string         `json:"id"`
	Type        string         `json:"type"`
	Name        string         `json:"name"`
	Config      map[string]any `json:"config,omitempty"`
	Description string         `json:"description,omitempty"`
}

// Definition is an immutable, versioned workflow definition.
type Definition struct {
	ID          string    `json:"id"`
	Version     int       `json:"version"`
	Name        string    `json:"name"`
	Nodes       []Node    `json:"nodes"`
	CreatedAt   time.Time `json:"createdAt"`
	Description string    `json:"description,omitempty"`
}

// ChangeKind enumerates how a node changed between two versions.
type ChangeKind string

const (
	ChangeAdded     ChangeKind = "added"
	ChangeRemoved   ChangeKind = "removed"
	ChangeSemantic  ChangeKind = "semantic"
	ChangeCosmetic  ChangeKind = "cosmetic"
	ChangeUnchanged ChangeKind = "unchanged"
)

// ConfigChange is a single path-level difference inside a node config.
type ConfigChange struct {
	Path   string `json:"path"`
	Before any    `json:"before,omitempty"`
	After  any    `json:"after,omitempty"`
}

// NodeChange describes the diff of one node.
type NodeChange struct {
	NodeID        string         `json:"nodeId"`
	Kind          ChangeKind     `json:"kind"`
	Before        *Node          `json:"before,omitempty"`
	After         *Node          `json:"after,omitempty"`
	ConfigChanges []ConfigChange `json:"configChanges,omitempty"`
}

// DefinitionDiff is the full diff between two definition versions.
type DefinitionDiff struct {
	WorkflowID  string       `json:"workflowId"`
	From        int          `json:"fromVersion"`
	To          int          `json:"toVersion"`
	GeneratedAt time.Time    `json:"generatedAt"`
	Changes     []NodeChange `json:"changes"`
}

// HasStructuralChange reports whether any node was added, removed or changed
// semantically (cosmetic-only differences do not require migration handling).
func (d DefinitionDiff) HasStructuralChange() bool {
	for _, change := range d.Changes {
		switch change.Kind {
		case ChangeAdded, ChangeRemoved, ChangeSemantic:
			return true
		}
	}
	return false
}
