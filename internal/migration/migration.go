// Package migration simulates and applies definition upgrades while keeping
// running instances pinned to their original version.
package migration

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	"wfupgrade/internal/diff"
	"wfupgrade/internal/store"
	"wfupgrade/internal/types"
)

// Service coordinates pre-migration simulation and upgrade application.
type Service struct {
	store *store.Store
}

// New builds a migration service.
func New(dataStore *store.Store) *Service {
	return &Service{store: dataStore}
}

// Simulate compares two versions and evaluates every non-finished instance
// against the target definition. The report and any manual tasks are
// persisted before the upgrade can be applied.
func (s *Service) Simulate(from, to types.Definition) (types.MigrationSimulation, error) {
	definitionDiff := diff.Compare(from, to)
	semanticByNode := map[string]types.NodeChange{}
	removedByNode := map[string]types.Node{}
	for _, change := range definitionDiff.Changes {
		if change.Kind == types.ChangeSemantic {
			semanticByNode[change.NodeID] = change
		}
		if change.Kind == types.ChangeRemoved && change.Before != nil {
			removedByNode[change.NodeID] = *change.Before
		}
	}

	simulation := types.MigrationSimulation{
		ID:          newSimulationID(),
		WorkflowID:  to.ID,
		FromVersion: from.Version,
		ToVersion:   to.Version,
		Diff:        definitionDiff,
		CreatedAt:   time.Now().UTC(),
	}

	for _, instance := range s.store.ListInstances() {
		if instance.WorkflowID != to.ID || instance.Status == types.StatusCompleted ||
			instance.Status == types.StatusFailed {
			continue
		}

		report := s.evaluateInstance(instance, from, semanticByNode, removedByNode)
		simulation.Instances = append(simulation.Instances, report)
		for _, step := range report.RemainingStepDiffs {
			if step.Mappable || step.ManualTaskID == "" {
				continue
			}
			simulation.ManualTaskIDs = append(simulation.ManualTaskIDs, step.ManualTaskID)
		}
	}

	if err := s.store.PutSimulation(simulation); err != nil {
		return types.MigrationSimulation{}, err
	}
	_, _ = s.store.AppendHistory(types.HistoryEvent{
		Type:       types.EventMigrationPreview,
		WorkflowID: to.ID,
		Message: fmt.Sprintf("migration preview v%d -> v%d: %d instances, %d manual tasks",
			from.Version, to.Version, len(simulation.Instances), len(simulation.ManualTaskIDs)),
		Payload: map[string]any{
			"simulationId": simulation.ID,
			"manualTasks":  len(simulation.ManualTaskIDs),
		},
	})
	return simulation, nil
}

func (s *Service) evaluateInstance(
	instance types.Instance,
	from types.Definition,
	semantic map[string]types.NodeChange,
	removed map[string]types.Node,
) types.InstanceMigration {
	report := types.InstanceMigration{
		InstanceID:    instance.ID,
		Status:        instance.Status,
		BoundVersion:  instance.DefinitionVersion,
		TargetVersion: from.Version + 1,
		// Running instances keep their bound snapshot until they finish.
		Strategy: "pin-to-bound-version-until-complete",
	}

	for stepIndex := instance.CurrentStep; stepIndex < len(from.Nodes); stepIndex++ {
		node := from.Nodes[stepIndex]
		state := instance.NodeStates[node.ID]
		stepDiff := types.StepDiff{
			NodeID:        node.ID,
			NodeName:      node.Name,
			CurrentStatus: state.Status,
			Mappable:      true,
		}

		if removedNode, isRemoved := removed[node.ID]; isRemoved {
			stepDiff.Mappable = false
			stepDiff.Reason = "node removed in target version: " + removedNode.Name
			stepDiff.ManualTaskID = s.enqueue(instance, node, stepDiff.Reason,
				"no replacement node exists in the new definition")
		} else if change, isSemantic := semantic[node.ID]; isSemantic {
			stepDiff.ConfigChanges = change.ConfigChanges
			stepDiff.Mappable = false
			stepDiff.Reason = "node semantics changed and in-flight state cannot be mapped automatically"
			stepDiff.ManualTaskID = s.enqueue(instance, node, stepDiff.Reason,
				fmt.Sprintf("%d config path(s) differ", len(change.ConfigChanges)))
		}

		if !stepDiff.Mappable {
			report.UnmappableCount++
		}
		report.RemainingStepDiffs = append(report.RemainingStepDiffs, stepDiff)
	}
	return report
}

func (s *Service) enqueue(instance types.Instance, node types.Node, reason, detail string) string {
	task := types.ManualTask{
		ID:         newTaskID(),
		InstanceID: instance.ID,
		WorkflowID: instance.WorkflowID,
		NodeID:     node.ID,
		Reason:     reason,
		Detail:     detail,
		Status:     types.ManualPending,
		CreatedAt:  time.Now().UTC(),
	}
	if err := s.store.PutManualTask(task); err != nil {
		return ""
	}
	_, _ = s.store.AppendHistory(types.HistoryEvent{
		Type:       types.EventManualQueued,
		InstanceID: instance.ID,
		WorkflowID: instance.WorkflowID,
		Message:    reason,
		Payload: map[string]any{
			"manualTaskId": task.ID,
			"nodeId":       node.ID,
		},
	})
	return task.ID
}

// Apply marks a simulated upgrade as applied. Instances are not migrated:
// they keep executing against their pinned snapshot, while new instances use
// the newly published version.
func (s *Service) Apply(simulationID string) (types.MigrationSimulation, error) {
	simulation, ok := s.store.GetSimulation(simulationID)
	if !ok {
		return types.MigrationSimulation{}, fmt.Errorf("simulation %q not found", simulationID)
	}
	if simulation.Applied {
		return simulation, fmt.Errorf("simulation %q already applied", simulationID)
	}
	if _, ok := s.store.GetDefinition(simulation.WorkflowID, simulation.ToVersion); !ok {
		return simulation, fmt.Errorf("target snapshot v%d must be published before applying",
			simulation.ToVersion)
	}

	now := time.Now().UTC()
	simulation.Applied = true
	simulation.AppliedAt = &now
	if err := s.store.PutSimulation(simulation); err != nil {
		return types.MigrationSimulation{}, err
	}
	_, _ = s.store.AppendHistory(types.HistoryEvent{
		Type:       types.EventMigrationApplied,
		WorkflowID: simulation.WorkflowID,
		Message: fmt.Sprintf("upgrade v%d -> v%d applied; running instances stay pinned",
			simulation.FromVersion, simulation.ToVersion),
		Payload: map[string]any{"simulationId": simulation.ID},
	})
	return simulation, nil
}

func newSimulationID() string {
	return "sim-" + randomSuffix()
}

func newTaskID() string {
	return "task-" + randomSuffix()
}

func randomSuffix() string {
	random := make([]byte, 6)
	_, _ = rand.Read(random)
	return hex.EncodeToString(random)
}
