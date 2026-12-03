package engine

import (
	"context"

	"agentcancel/internal/agent"
	"agentcancel/internal/event"
)

// finalizeCancellation 在取消发生后：等待在途不可逆调用（由 executeCall 完成），
// 跳过剩余排队步骤，写入可恢复的取消结果并持久化最后检查点。
func (e *Engine) finalizeCancellation(ctx context.Context, task *agent.Task) (*agent.Checkpoint, error) {
	cause := context.Cause(ctx)
	if cause == nil {
		cause = agent.ErrTaskCanceled
	}

	e.mu.Lock()

	var skipped []string
	for i := range task.Steps {
		if i <= e.cp.LastCompletedIndex {
			continue
		}
		switch e.stepStates[i] {
		case agent.StepCompleted, agent.StepCanceled:
		case agent.StepRunning:
			e.stepStates[i] = agent.StepCanceled
		case agent.StepPending:
			e.stepStates[i] = agent.StepSkipped
			skipped = append(skipped, task.Steps[i].Name)
		}
	}

	inFlight := append([]string(nil), e.canceledInFlight...)
	reconIDs := append([]string(nil), e.pendingRecon...)

	result := &agent.CancelResult{
		CanceledAt:           e.now(),
		Cause:                cause.Error(),
		QueuedSkipped:        skipped,
		InFlightIrreversible: inFlight,
		ReconciliationIDs:    reconIDs,
	}
	e.cp.Cancel = result
	e.cp.CancelHistory = append(e.cp.CancelHistory, *result)
	e.cp.State = agent.StateCanceled
	if err := e.persistLocked(); err != nil {
		e.mu.Unlock()
		return nil, err
	}
	cp := e.cp
	e.mu.Unlock()

	e.publishCancelEvents(skipped)
	return cp, cause
}

func (e *Engine) publishCancelEvents(skipped []string) {
	e.mu.Lock()
	bus := e.bus
	e.mu.Unlock()
	for _, name := range skipped {
		bus.Publish(event.Event{Name: "step.skipped", Data: name})
	}
	bus.Publish(event.Event{Name: "task.canceled"})
}
