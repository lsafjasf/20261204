package migration

import (
	"fmt"
	"time"

	"wfupgrade/internal/types"
)

// ResolveManualTask marks a queued task as resolved or ignored and records
// the operator's note in the append-only history.
func (s *Service) ResolveManualTask(taskID, resolution, operator string, ignore bool) (types.ManualTask, error) {
	task, ok := s.store.GetManualTask(taskID)
	if !ok {
		return types.ManualTask{}, fmt.Errorf("manual task %q not found", taskID)
	}
	if task.Status != types.ManualPending {
		return task, fmt.Errorf("manual task %q is already %s", taskID, task.Status)
	}

	now := time.Now().UTC()
	if ignore {
		task.Status = types.ManualIgnored
	} else {
		task.Status = types.ManualResolved
	}
	task.ResolvedAt = &now
	task.Resolution = resolution
	task.ResolvedBy = operator

	if err := s.store.PutManualTask(task); err != nil {
		return types.ManualTask{}, err
	}
	_, _ = s.store.AppendHistory(types.HistoryEvent{
		Type:       types.EventManualResolved,
		InstanceID: task.InstanceID,
		WorkflowID: task.WorkflowID,
		Message:    fmt.Sprintf("manual task %s marked %s", taskID, task.Status),
		Payload: map[string]any{
			"manualTaskId": task.ID,
			"resolution":   resolution,
			"operator":     operator,
			"ignored":      ignore,
		},
	})
	return task, nil
}
