package engine

import (
	"context"
	"log"
	"time"
)

// startLocked launches a ready task, reusing an in-flight or completed
// shared call when the tool+args signature matches an earlier task.
func (e *Engine) startLocked(t *task) {
	key := dedupKey(t.spec.Tool, t.spec.Args)
	if call, ok := e.calls[key]; ok {
		call.refs++
		t.call = call
		t.state.DedupedOf = call.owner
		e.transitionLocked(t, StatusDeduped, "duplicate args of "+call.owner+": call executes once")
		e.active++
		e.wg.Add(1)
		go e.waitCall(t)
		return
	}
	call := &sharedCall{
		owner: t.spec.ID,
		tool:  t.spec.Tool,
		args:  t.spec.Args,
		done:  make(chan struct{}),
		refs:  1,
	}
	call.ctx, call.cancel = context.WithCancel(e.rootCtx)
	e.calls[key] = call
	t.call = call
	e.transitionLocked(t, StatusRunning, "")
	e.active++
	e.wg.Add(2)
	go e.runCall(call)
	go e.waitCall(t)
}

// runCall performs the actual tool execution under the concurrency
// limit and resolves the shared call exactly once.
func (e *Engine) runCall(call *sharedCall) {
	defer e.wg.Done()
	select {
	case e.sem <- struct{}{}:
		defer func() { <-e.sem }()
	case <-call.ctx.Done():
		e.resolveCall(call, nil, call.ctx.Err())
		return
	}
	res, err := e.exec.Call(call.ctx, call.tool, call.args)
	e.resolveCall(call, res, err)
}

func (e *Engine) resolveCall(call *sharedCall, res any, err error) {
	e.mu.Lock()
	call.result, call.err = res, err
	close(call.done)
	e.mu.Unlock()
}

// waitCall awaits the shared call result or an independent cancel of
// this specific subtask, then settles the task state.
func (e *Engine) waitCall(t *task) {
	defer e.wg.Done()
	select {
	case <-t.call.done:
	case <-t.ctx.Done():
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	defer func() { e.active--; e.cond.Broadcast() }()

	select {
	case <-t.call.done:
	default:
		// Independent cancel won the race: detach from the shared call.
		// The call itself is aborted only when no task needs it anymore.
		t.call.refs--
		if t.call.refs == 0 {
			t.call.cancel()
		}
		reason := "independent cancel of subtask"
		if e.rootCtx.Err() != nil {
			reason = "user cancel propagated to subtask"
		}
		e.transitionLocked(t, StatusCanceled, reason)
		return
	}

	switch {
	case t.call.err == nil:
		t.state.Result = t.call.result
		e.transitionLocked(t, StatusSucceeded, "")
	case e.rootCtx.Err() != nil:
		e.transitionLocked(t, StatusCanceled, "user cancel propagated to subtask")
	default:
		t.state.Error = t.call.err.Error()
		e.transitionLocked(t, StatusFailed, t.call.err.Error())
	}
}

// transitionLocked records a verifiable state change and persists it.
func (e *Engine) transitionLocked(t *task, to Status, reason string) {
	now := time.Now()
	t.state.History = append(t.state.History, Transition{At: now, From: t.state.Status, To: to, Reason: reason})
	t.state.Status = to
	switch to {
	case StatusRunning:
		t.state.StartedAt = &now
	case StatusSucceeded, StatusFailed, StatusCanceled, StatusSkipped:
		t.state.FinishedAt = &now
	}
	e.persistLocked(t)
	e.cond.Broadcast()
}

func (e *Engine) persistLocked(t *task) {
	if err := e.store.SaveTask(t.state); err != nil {
		log.Printf("engine: persist task %s: %v", t.spec.ID, err)
	}
}
