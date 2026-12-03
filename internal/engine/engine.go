// Package engine orchestrates workflow instances using only the Go standard
// library: goroutines, context cancellation, tickers and channels.
package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"wfupgrade/internal/mock"
	"wfupgrade/internal/store"
	"wfupgrade/internal/types"
)

// Engine runs instances against the definition version they were started on.
type Engine struct {
	store    *store.Store
	executor *mock.Executor

	mu       sync.Mutex
	cancels  map[string]context.CancelFunc
	wg       sync.WaitGroup
	tickGap  time.Duration
	shutdown bool
}

// New builds an engine. tickGap controls pacing between node executions.
func New(dataStore *store.Store, tickGap time.Duration) *Engine {
	if tickGap <= 0 {
		tickGap = 250 * time.Millisecond
	}
	return &Engine{
		store:    dataStore,
		executor: mock.NewExecutor(),
		cancels:  map[string]context.CancelFunc{},
		tickGap:  tickGap,
	}
}

// StartInstance pins the current latest definition version to a new instance
// and launches its orchestration goroutine.
func (e *Engine) StartInstance(workflowID string, input map[string]any) (*types.Instance, error) {
	version, ok := e.store.LatestVersion(workflowID)
	if !ok {
		return nil, fmt.Errorf("workflow %q not found", workflowID)
	}
	definition, ok := e.store.GetDefinition(workflowID, version)
	if !ok {
		return nil, fmt.Errorf("snapshot for %s v%d missing", workflowID, version)
	}

	now := time.Now().UTC()
	instance := &types.Instance{
		ID:                newInstanceID(),
		WorkflowID:        workflowID,
		DefinitionVersion: version,
		Status:            types.StatusRunning,
		NodeStates:        map[string]types.NodeState{},
		Input:             input,
		StartedAt:         now,
		UpdatedAt:         now,
	}
	for _, node := range definition.Nodes {
		instance.NodeStates[node.ID] = types.NodeState{
			NodeID: node.ID,
			Status: types.NodePending,
		}
	}

	if err := e.store.PutInstance(instance); err != nil {
		return nil, err
	}
	if _, err := e.store.AppendHistory(types.HistoryEvent{
		Type:       types.EventInstanceStarted,
		InstanceID: instance.ID,
		WorkflowID: workflowID,
		Message:    fmt.Sprintf("instance started on v%d", version),
		Payload: map[string]any{
			"definitionVersion": version,
		},
	}); err != nil {
		return nil, err
	}

	e.launch(instance.ID)
	// Return a snapshot copy: the orchestration goroutine keeps mutating
	// the working instance, so callers must not share that pointer.
	launched := cloneInstance(instance)
	return launched, nil
}

func cloneInstance(source *types.Instance) *types.Instance {
	clone := *source
	clone.NodeStates = make(map[string]types.NodeState, len(source.NodeStates))
	for key, state := range source.NodeStates {
		stateCopy := state
		if state.StartedAt != nil {
			started := *state.StartedAt
			stateCopy.StartedAt = &started
		}
		if state.FinishedAt != nil {
			finished := *state.FinishedAt
			stateCopy.FinishedAt = &finished
		}
		if state.Output != nil {
			stateCopy.Output = cloneMap(state.Output)
		}
		clone.NodeStates[key] = stateCopy
	}
	if source.Input != nil {
		clone.Input = cloneMap(source.Input)
	}
	if source.FinishedAt != nil {
		finished := *source.FinishedAt
		clone.FinishedAt = &finished
	}
	return &clone
}

func cloneMap(source map[string]any) map[string]any {
	clone := make(map[string]any, len(source))
	for key, value := range source {
		switch nested := value.(type) {
		case map[string]any:
			clone[key] = cloneMap(nested)
		default:
			clone[key] = value
		}
	}
	return clone
}

func (e *Engine) launch(instanceID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.shutdown {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	e.cancels[instanceID] = cancel
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.runInstance(ctx, instanceID)
	}()
}

func (e *Engine) runInstance(ctx context.Context, instanceID string) {
	ticker := time.NewTicker(e.tickGap)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		instance, ok := e.store.GetInstance(instanceID)
		if !ok {
			return
		}
		if instance.Status == types.StatusPaused {
			continue
		}
		if instance.Status != types.StatusRunning {
			return
		}

		definition, ok := e.store.GetDefinition(instance.WorkflowID, instance.DefinitionVersion)
		if !ok {
			e.failInstance(&instance, "pinned definition snapshot missing")
			return
		}
		if instance.CurrentStep >= len(definition.Nodes) {
			e.completeInstance(&instance)
			return
		}

		node := definition.Nodes[instance.CurrentStep]
		e.executeNode(ctx, &instance, definition, node)
	}
}

func (e *Engine) executeNode(ctx context.Context, instance *types.Instance, definition types.Definition, node types.Node) {
	now := time.Now().UTC()
	state := instance.NodeStates[node.ID]
	state.Status = types.NodeRunning
	state.Attempts++
	state.StartedAt = &now
	instance.NodeStates[node.ID] = state
	instance.UpdatedAt = now

	if err := e.store.PutInstance(instance); err != nil {
		return
	}
	_, _ = e.store.AppendHistory(types.HistoryEvent{
		Type:       types.EventNodeStarted,
		InstanceID: instance.ID,
		WorkflowID: instance.WorkflowID,
		Message:    fmt.Sprintf("node %q started on v%d", node.ID, definition.Version),
	})

	result := e.executor.Execute(ctx, node, instance.Input)

	currentInstance, _ := e.store.GetInstance(instance.ID)
	instance = &currentInstance
	if errors.Is(result.Error, context.Canceled) {
		return
	}
	finished := time.Now().UTC()
	state = instance.NodeStates[node.ID]
	state.FinishedAt = &finished

	if result.Error != nil {
		state.Status = types.NodeFailed
		state.LastError = result.Error.Error()
		instance.NodeStates[node.ID] = state
		instance.Status = types.StatusFailed
		instance.UpdatedAt = finished
		_ = e.store.PutInstance(instance)
		_, _ = e.store.AppendHistory(types.HistoryEvent{
			Type:       types.EventNodeFailed,
			InstanceID: instance.ID,
			WorkflowID: instance.WorkflowID,
			Message:    result.Error.Error(),
			Payload:    map[string]any{"nodeId": node.ID},
		})
		return
	}

	state.Status = types.NodeSucceeded
	state.Output = result.Output
	instance.NodeStates[node.ID] = state
	instance.CurrentStep++
	instance.UpdatedAt = finished
	_ = e.store.PutInstance(instance)
	_, _ = e.store.AppendHistory(types.HistoryEvent{
		Type:       types.EventNodeSucceeded,
		InstanceID: instance.ID,
		WorkflowID: instance.WorkflowID,
		Message:    fmt.Sprintf("node %q succeeded", node.ID),
		Payload:    map[string]any{"nodeId": node.ID, "output": result.Output},
	})

	if instance.CurrentStep >= len(definition.Nodes) {
		e.completeInstance(instance)
	}
}

func (e *Engine) completeInstance(instance *types.Instance) {
	now := time.Now().UTC()
	instance.Status = types.StatusCompleted
	instance.FinishedAt = &now
	instance.UpdatedAt = now
	_ = e.store.PutInstance(instance)
	_, _ = e.store.AppendHistory(types.HistoryEvent{
		Type:       types.EventInstanceCompleted,
		InstanceID: instance.ID,
		WorkflowID: instance.WorkflowID,
		Message:    fmt.Sprintf("instance finished on v%d", instance.DefinitionVersion),
	})
	e.cleanupCancel(instance.ID)
}

func (e *Engine) failInstance(instance *types.Instance, reason string) {
	now := time.Now().UTC()
	instance.Status = types.StatusFailed
	instance.UpdatedAt = now
	_ = e.store.PutInstance(instance)
	_, _ = e.store.AppendHistory(types.HistoryEvent{
		Type:       types.EventInstanceFailed,
		InstanceID: instance.ID,
		WorkflowID: instance.WorkflowID,
		Message:    reason,
	})
	e.cleanupCancel(instance.ID)
}

// Pause halts step advancement for a running instance.
func (e *Engine) Pause(instanceID string) error {
	instance, ok := e.store.GetInstance(instanceID)
	if !ok {
		return fmt.Errorf("instance %q not found", instanceID)
	}
	if instance.Status != types.StatusRunning {
		return fmt.Errorf("instance is %s, pause requires running", instance.Status)
	}
	instance.Status = types.StatusPaused
	instance.UpdatedAt = time.Now().UTC()
	if err := e.store.PutInstance(&instance); err != nil {
		return err
	}
	_, _ = e.store.AppendHistory(types.HistoryEvent{
		Type:       types.EventInstancePaused,
		InstanceID: instanceID,
		WorkflowID: instance.WorkflowID,
	})
	return nil
}

// Resume continues a paused instance without changing its bound version.
func (e *Engine) Resume(instanceID string) error {
	instance, ok := e.store.GetInstance(instanceID)
	if !ok {
		return fmt.Errorf("instance %q not found", instanceID)
	}
	if instance.Status != types.StatusPaused {
		return fmt.Errorf("instance is %s, resume requires paused", instance.Status)
	}
	instance.Status = types.StatusRunning
	instance.UpdatedAt = time.Now().UTC()
	if err := e.store.PutInstance(&instance); err != nil {
		return err
	}
	_, _ = e.store.AppendHistory(types.HistoryEvent{
		Type:       types.EventInstanceResumed,
		InstanceID: instanceID,
		WorkflowID: instance.WorkflowID,
	})
	return nil
}

// Shutdown cancels every in-flight goroutine and waits for them to exit.
func (e *Engine) Shutdown() {
	e.mu.Lock()
	e.shutdown = true
	cancels := make([]context.CancelFunc, 0, len(e.cancels))
	for _, cancel := range e.cancels {
		cancels = append(cancels, cancel)
	}
	e.mu.Unlock()

	for _, cancel := range cancels {
		cancel()
	}
	e.wg.Wait()
}

func (e *Engine) cleanupCancel(instanceID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if cancel, ok := e.cancels[instanceID]; ok {
		cancel()
		delete(e.cancels, instanceID)
	}
}

func newInstanceID() string {
	random := make([]byte, 4)
	_, _ = rand.Read(random)
	return fmt.Sprintf("inst-%d-%s", time.Now().UnixNano(), hex.EncodeToString(random))
}
