package revoke

import (
	"fmt"
	"strings"
)

// TaskFinishResult 汇总任务结束后延迟清理队列的 drained 情况。
type TaskFinishResult struct {
	TaskID        string              `json:"task_id"`
	Finished      bool                `json:"finished"`
	Cleaned       []string            `json:"cleaned_attachment_ids"`
	StillWaiting  map[string][]string `json:"still_waiting"`
	CompletedPCLs []string            `json:"completed_cleanup_ids"`
}

// FinishTask 把运行中任务标记为成功结束，并推进延迟清理队列：
// 若某附件的等待任务集合因此清空，则真正删除 mock 内容并把清理条目标记为 cleaned；
// 若仍有其他运行任务引用，则保留内容并更新等待集合。
func (s *Service) FinishTask(taskID string) (*TaskFinishResult, error) {
	taskID = strings.TrimSpace(taskID)
	s.mu.Lock()
	defer s.mu.Unlock()

	task, ok := s.tasks[taskID]
	if !ok {
		return nil, fmt.Errorf("%w: 任务 %s", ErrNotFound, taskID)
	}
	if task.Status != TaskRunning {
		return nil, fmt.Errorf("%w: 任务 %s 当前状态=%s，仅运行中任务可结束并触发清理",
			ErrInvalidInput, taskID, task.Status)
	}

	now := s.now()
	task.Status = TaskSucceeded
	task.UpdatedAt = now
	if _, err := s.appendChainEvent(EvtTaskFinished, "task-runner:"+taskID, map[string]any{
		"task_id": taskID, "title": task.Title, "agent_id": task.AgentID,
		"status": string(TaskSucceeded),
	}); err != nil {
		return nil, err
	}

	result := &TaskFinishResult{
		TaskID: taskID, Finished: true,
		Cleaned:       []string{},
		StillWaiting:  map[string][]string{},
		CompletedPCLs: []string{},
	}

	doc := s.audit.Snapshot()
	updated := make(map[string]PendingCleanup)
	for i := range doc.PendingCleanups {
		pc := doc.PendingCleanups[i]
		if pc.Status != "pending" || !containsString(pc.WaitingTasks, taskID) {
			continue
		}
		remaining := uniqueSorted(removeString(pc.WaitingTasks, taskID))
		if len(remaining) > 0 {
			pc.WaitingTasks = remaining
			pc.UpdatedAt = now
			updated[pc.ID] = pc
			result.StillWaiting[pc.AttachmentID] = remaining
			if _, err := s.appendChainEvent(EvtCleanupWaiting, "task-runner:"+taskID, map[string]any{
				"pending_cleanup_id": pc.ID, "attachment_id": pc.AttachmentID,
				"waiting_tasks": remaining,
			}); err != nil {
				return nil, err
			}
			continue
		}

		// 最后一个运行任务结束：执行延迟清理，删除 mock 附件块。
		if err := s.blobs.Delete(pc.AttachmentID); err != nil {
			return nil, err
		}
		cleanedAt := now
		pc.WaitingTasks = []string{}
		pc.Status = "cleaned"
		pc.BlobDeleted = true
		pc.CleanedAt = &cleanedAt
		pc.UpdatedAt = now
		updated[pc.ID] = pc
		result.Cleaned = append(result.Cleaned, pc.AttachmentID)
		result.CompletedPCLs = append(result.CompletedPCLs, pc.ID)
		if att, ok := s.attachments[pc.AttachmentID]; ok {
			att.State = AttachCleaned
		}
		if _, err := s.appendChainEvent(EvtCleanupCompleted, "task-runner:"+taskID, map[string]any{
			"pending_cleanup_id": pc.ID, "attachment_id": pc.AttachmentID,
			"audit_id": pc.AuditID, "blob_deleted": true, "trigger_task": taskID,
		}); err != nil {
			return nil, err
		}
	}

	count, head := s.evidence.Head()
	if err := s.audit.Update(func(d *AuditDocument) {
		for id, pc := range updated {
			upsertPendingCleanup(d, pc)
			_ = id
		}
		d.Evidence = EvidenceRef{File: "evidence-chain.json", Count: count, HeadHash: head}
	}); err != nil {
		return nil, err
	}
	return result, nil
}
