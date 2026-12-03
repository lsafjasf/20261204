package engine

import (
	"context"
	"sync"

	"agentcancel/internal/agent"
	"agentcancel/internal/event"
	"agentcancel/internal/store"
)

func (e *Engine) publish(ev event.Event) {
	e.mu.Lock()
	bus := e.bus
	e.mu.Unlock()
	bus.Publish(ev)
}

func (e *Engine) setStepState(index int, state agent.StepState) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stepStates[index] = state
}

func (e *Engine) addInFlight(id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.inFlight = append(e.inFlight, id)
}

func (e *Engine) removeInFlight(id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i, v := range e.inFlight {
		if v == id {
			e.inFlight = append(e.inFlight[:i], e.inFlight[i+1:]...)
			return
		}
	}
}

func (e *Engine) addPendingRecon(id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.pendingRecon = append(e.pendingRecon, id)
}

func (e *Engine) addCanceledInFlight(id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.canceledInFlight = append(e.canceledInFlight, id)
}

func (e *Engine) persistLocked() error {
	e.cp.UpdatedAt = e.now()
	e.cp.PendingReconciliation = len(e.pendingRecon)
	return e.cpStore.Save(e.cp)
}

// execute 从 start 索引开始排队执行步骤。
func (e *Engine) execute(ctx context.Context, task *agent.Task, start int) (*agent.Checkpoint, error) {
	defer e.Bus().Close()

	if ctx.Err() != nil {
		return e.finalizeCancellation(ctx, task)
	}

	e.mu.Lock()
	e.cp.State = agent.StateRunning
	if err := e.persistLocked(); err != nil {
		e.mu.Unlock()
		return nil, err
	}
	e.mu.Unlock()
	e.publish(event.Event{Name: "task.started", Data: task.ID})

	for i := start; i < len(task.Steps); i++ {
		if ctx.Err() != nil {
			return e.finalizeCancellation(ctx, task)
		}

		step := task.Steps[i]
		e.setStepState(i, agent.StepRunning)
		e.publish(event.Event{Name: "step.started", Data: step.Name})

		result, err := e.runStep(ctx, task.ID, step, i)

		e.mu.Lock()
		e.cp.Completed = append(e.cp.Completed, result)
		if err != nil {
			if ctx.Err() != nil {
				e.mu.Unlock()
				return e.finalizeCancellation(ctx, task)
			}
			e.cp.State = agent.StateFailed
			if perr := e.persistLocked(); perr != nil {
				e.mu.Unlock()
				return nil, perr
			}
			e.mu.Unlock()
			return e.cp, err
		}
		e.cp.LastCompletedIndex = i
		if perr := e.persistLocked(); perr != nil {
			e.mu.Unlock()
			return nil, perr
		}
		e.mu.Unlock()
		e.publish(event.Event{Name: "step.completed", Data: step.Name})
	}

	e.mu.Lock()
	e.cp.State = agent.StateCompleted
	if err := e.persistLocked(); err != nil {
		e.mu.Unlock()
		return nil, err
	}
	e.mu.Unlock()
	e.publish(event.Event{Name: "task.completed", Data: task.ID})
	return e.cp, nil
}

func (e *Engine) runStep(ctx context.Context, taskID string, step agent.Step, index int) (agent.StepResult, error) {
	sr := agent.StepResult{
		Index:     index,
		Name:      step.Name,
		StartedAt: e.now(),
	}

	var (
		output any
		err    error
	)
	switch {
	case len(step.Parallel) > 0:
		output, err = e.runParallel(ctx, taskID, index, step)
	case step.Tool != nil:
		output, err = e.executeCall(ctx, taskID, index, step.Name, agent.ToolCall{Tool: step.Tool, Input: step.Input})
	default:
		err = step.Run(ctx)
	}

	sr.FinishedAt = e.now()
	sr.Output = output
	if err != nil {
		sr.Err = err.Error()
		if ctx.Err() != nil {
			sr.State = agent.StepCanceled
		} else {
			sr.State = agent.StepFailed
		}
		e.setStepState(index, sr.State)
		return sr, err
	}
	sr.State = agent.StepCompleted
	e.setStepState(index, agent.StepCompleted)
	return sr, nil
}

type parallelResult struct {
	index int
	value any
	err   error
}

// runParallel 并发执行一批工具调用，ctx 的停止信号传播给每个调用。
func (e *Engine) runParallel(ctx context.Context, taskID string, index int, step agent.Step) (any, error) {
	gctx, gcancel := context.WithCancel(ctx)
	defer gcancel()

	results := make([]parallelResult, len(step.Parallel))
	resCh := make(chan parallelResult, len(step.Parallel))
	var wg sync.WaitGroup

	for i, call := range step.Parallel {
		wg.Add(1)
		go func(i int, call agent.ToolCall) {
			defer wg.Done()
			value, err := e.executeCall(gctx, taskID, index, step.Name, call)
			if err != nil && gctx.Err() == nil {
				gcancel()
			}
			resCh <- parallelResult{index: i, value: value, err: err}
		}(i, call)
	}
	wg.Wait()
	close(resCh)

	var firstErr error
	for res := range resCh {
		results[res.index] = res
		if res.err != nil && firstErr == nil {
			firstErr = res.err
		}
	}

	values := make([]any, len(results))
	for i, res := range results {
		values[i] = res.value
	}
	if firstErr != nil {
		return values, firstErr
	}
	return values, nil
}

// executeCall 执行单次工具调用。不可逆调用一旦发出就脱离取消上下文，
// 取消时必须等待真实结果并写入对账记录。
func (e *Engine) executeCall(ctx context.Context, taskID string, index int, stepName string, call agent.ToolCall) (any, error) {
	if !call.Tool.Irreversible() {
		return call.Tool.Execute(ctx, call.Input)
	}

	callID := e.newID("call")
	rec := store.IrreversibleCallRecord{
		ID:        callID,
		TaskID:    taskID,
		StepName:  stepName,
		ToolName:  call.Tool.Name(),
		Input:     call.Input,
		Status:    store.CallInFlight,
		StartedAt: e.now(),
	}
	if err := e.callStore.Append(rec); err != nil {
		return nil, err
	}
	e.addInFlight(callID)

	type outcome struct {
		value any
		err   error
	}
	done := make(chan outcome, 1)
	go func() {
		value, err := call.Tool.Execute(context.WithoutCancel(ctx), call.Input)
		done <- outcome{value: value, err: err}
	}()

	select {
	case <-ctx.Done():
		e.addCanceledInFlight(callID)

		recID := e.newID("recon")
		rr := store.ReconciliationRecord{
			ID:        recID,
			TaskID:    taskID,
			CallID:    callID,
			ToolName:  call.Tool.Name(),
			State:     store.ReconcilePending,
			Note:      "取消时调用已发出且在途，等待真实结果后对账",
			CreatedAt: e.now(),
		}
		if err := e.recStore.Append(rr); err != nil {
			return nil, err
		}
		if e.onInFlightReconcile != nil {
			e.onInFlightReconcile(callID)
		}
		rec.ReconcileID = recID
		if err := e.callStore.Update(rec); err != nil {
			return nil, err
		}

		res := <-done
		e.removeInFlight(callID)
		finished := e.now()
		rec.FinishedAt = &finished
		if res.err != nil {
			rec.Status = store.CallFailed
			rec.Error = res.err.Error()
			rr.Outcome = "failed"
		} else {
			rec.Status = store.CallSucceeded
			rec.Output = res.value
			rr.Outcome = "succeeded"
		}
		if err := e.callStore.Update(rec); err != nil {
			return nil, err
		}
		if err := e.recStore.Update(rr); err != nil {
			return nil, err
		}
		e.addPendingRecon(recID)

		if cause := context.Cause(ctx); cause != nil {
			return res.value, cause
		}
		return res.value, ctx.Err()

	case res := <-done:
		e.removeInFlight(callID)
		finished := e.now()
		rec.FinishedAt = &finished
		if res.err != nil {
			rec.Status = store.CallFailed
			rec.Error = res.err.Error()
		} else {
			rec.Status = store.CallSucceeded
			rec.Output = res.value
		}
		if err := e.callStore.Update(rec); err != nil {
			return nil, err
		}
		return res.value, res.err
	}
}
