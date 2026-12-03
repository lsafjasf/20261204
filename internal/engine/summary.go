package engine

import "time"

// buildSummary merges results and collects partial failure / cancel
// bookkeeping into the persisted run summary.
func (e *Engine) buildSummary(plan string, started time.Time) Summary {
	e.mu.Lock()
	defer e.mu.Unlock()
	sum := Summary{
		Plan:        plan,
		Status:      StatusSucceeded,
		StartedAt:   started,
		FinishedAt:  time.Now(),
		Results:     map[string]any{},
		Deduped:     map[string]string{},
		ToolExecNum: e.exec.ExecCount(),
	}
	for _, id := range e.order {
		st := e.tasks[id].state
		switch st.Status {
		case StatusSucceeded:
			sum.Results[id] = st.Result
			if st.DedupedOf != "" {
				sum.Deduped[id] = st.DedupedOf
			}
		case StatusFailed:
			sum.Failed = append(sum.Failed, id)
		case StatusCanceled:
			sum.Canceled = append(sum.Canceled, id)
		case StatusSkipped:
			sum.Skipped = append(sum.Skipped, id)
		}
	}
	switch {
	case len(sum.Failed) > 0:
		sum.Status = StatusFailed // partial failure: siblings still merged
	case len(sum.Canceled) > 0:
		sum.Status = StatusCanceled
	}
	return sum
}

// Snapshot returns a consistent copy of all task states, in plan order.
func (e *Engine) Snapshot() []TaskState {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]TaskState, 0, len(e.order))
	for _, id := range e.order {
		out = append(out, e.tasks[id].state)
	}
	return out
}

// Task returns a copy of one task state.
func (e *Engine) Task(id string) (TaskState, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, ok := e.tasks[id]
	if !ok {
		return TaskState{}, false
	}
	return t.state, true
}
