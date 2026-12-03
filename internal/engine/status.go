package engine

import (
	"encoding/json"
	"net/http"

	"agentcancel/internal/agent"
)

// StatusSnapshot 是状态页返回的只读快照。
type StatusSnapshot struct {
	TaskID                string               `json:"task_id"`
	State                 agent.TaskState      `json:"state"`
	LastCompletedIndex    int                  `json:"last_completed_index"`
	StepStates            []agent.StepState    `json:"step_states"`
	InFlightIrreversible  []string             `json:"in_flight_irreversible,omitempty"`
	PendingReconciliation []string             `json:"pending_reconciliation,omitempty"`
	Cancel                *agent.CancelResult  `json:"cancel,omitempty"`
	CancelHistory         []agent.CancelResult `json:"cancel_history,omitempty"`
	UpdatedAt             string               `json:"updated_at"`
}

// Snapshot 返回当前状态的一致性快照。
func (e *Engine) Snapshot() StatusSnapshot {
	e.mu.Lock()
	defer e.mu.Unlock()

	snap := StatusSnapshot{
		State:                 agent.StateQueued,
		LastCompletedIndex:    -1,
		StepStates:            append([]agent.StepState(nil), e.stepStates...),
		InFlightIrreversible:  append([]string(nil), e.inFlight...),
		PendingReconciliation: append([]string(nil), e.pendingRecon...),
	}
	if e.cp != nil {
		snap.TaskID = e.cp.TaskID
		snap.State = e.cp.State
		snap.LastCompletedIndex = e.cp.LastCompletedIndex
		snap.Cancel = e.cp.Cancel
		snap.CancelHistory = append([]agent.CancelResult(nil), e.cp.CancelHistory...)
		snap.UpdatedAt = e.cp.UpdatedAt.Format("2006-01-02T15:04:05.000Z07:00")
	}
	return snap
}

// StatusHandler 提供 GET 状态页，返回 JSON 快照。
func (e *Engine) StatusHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(e.Snapshot())
	})
}
