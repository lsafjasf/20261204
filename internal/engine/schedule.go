package engine

// scheduleLocked is the main scheduling loop. It promotes pending tasks
// whose dependencies all succeeded, skips tasks whose dependency chain
// failed or was canceled (partial failure handling), and blocks until
// the next state transition.
func (e *Engine) scheduleLocked() {
	for {
		pending := false
		for _, id := range e.order {
			t := e.tasks[id]
			if t.state.Status != StatusPending {
				continue
			}
			if e.rootCtx.Err() != nil {
				e.transitionLocked(t, StatusCanceled, "user cancel propagated to subtask")
				continue
			}
			ready, blockedBy := e.depsLocked(t)
			if blockedBy != "" {
				t.state.SkipReason = blockedBy
				e.transitionLocked(t, StatusSkipped, blockedBy)
				continue
			}
			if !ready {
				pending = true
				continue
			}
			e.startLocked(t)
		}
		if !pending && e.active == 0 {
			return
		}
		e.cond.Wait()
	}
}

// depsLocked reports whether all dependencies succeeded, or which
// dependency blocks this task because it did not succeed.
func (e *Engine) depsLocked(t *task) (ready bool, blockedBy string) {
	for _, dep := range t.spec.Deps {
		switch e.tasks[dep].state.Status {
		case StatusSucceeded:
		case StatusFailed, StatusCanceled, StatusSkipped:
			return false, "dependency " + dep + " ended as " + string(e.tasks[dep].state.Status)
		default:
			return false, ""
		}
	}
	return true, ""
}
