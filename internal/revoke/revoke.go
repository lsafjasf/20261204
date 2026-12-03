package revoke

import (
	"fmt"
	"strings"
)

// RevokeResult 是撤销操作的返回，包含记录与延迟清理条目。
type RevokeResult struct {
	Revocation     *RevocationRecord `json:"revocation"`
	PendingCleanup *PendingCleanup   `json:"pending_cleanup,omitempty"`
	References     []*Reference      `json:"references"`
}

// RevokeAttachment 撤销某附件的全部引用：先沿回答/会话/任务三层查找所有引用，
// 再统一置为 revoked、阻止新访问、生成最小审计标识，并为仍被运行任务引用的
// 附件建立延迟清理条目；全过程写入哈希证据链并同步 audit.json。
func (s *Service) RevokeAttachment(attID string, in RevokeInput) (*RevokeResult, error) {
	attID = strings.TrimSpace(attID)
	reason := strings.TrimSpace(in.Reason)
	operator := strings.TrimSpace(in.Operator)
	if attID == "" || reason == "" {
		return nil, fmt.Errorf("%w: attachment_id 与撤销原因不能为空", ErrInvalidInput)
	}
	if operator == "" {
		operator = "未署名操作员"
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	att, ok := s.attachments[attID]
	if !ok {
		return nil, fmt.Errorf("%w: 附件 %s", ErrNotFound, attID)
	}
	if att.State == AttachRevoked || att.State == AttachCleaned {
		return nil, fmt.Errorf("%w: 附件 %s 当前状态=%s", ErrAlreadyRevoked, attID, att.State)
	}

	// 1) 沿回答、会话、任务查找全部引用。
	refs := s.findReferencesLocked(attID)
	byLayer := map[string]int{string(LayerAnswer): 0, string(LayerSession): 0, string(LayerTask): 0}
	refIDs := make([]string, 0, len(refs))
	summaries := make([]RefSummary, 0, len(refs))
	for _, r := range refs {
		byLayer[string(r.Layer)]++
		refIDs = append(refIDs, r.ID)
		summaries = append(summaries, RefSummary{
			ReferenceID: r.ID, Layer: r.Layer, SourceID: r.SourceID, State: RefRevoked,
		})
	}

	now := s.now()
	auditID := NewID("AUD")
	revID := NewID("REV")

	// 2) 证据链：撤销请求与三层查找结果。
	if _, err := s.appendChainEvent(EvtRevocationRequested, operator, map[string]any{
		"attachment_id": attID, "operator": operator, "reason": reason,
	}); err != nil {
		return nil, err
	}
	if _, err := s.appendChainEvent(EvtReferencesFound, operator, map[string]any{
		"attachment_id": attID, "total": len(refs),
		"by_layer": byLayer, "reference_ids": refIDs,
	}); err != nil {
		return nil, err
	}

	// 3) 统一撤销全部引用并翻转附件访问状态：此后新访问一律阻止。
	// findReferencesLocked 返回的是拷贝，必须写回 s.refs 中的规范对象，
	// 引用页、重新授权与访问控制才能读到最新状态。
	for _, r := range refs {
		if canonical, ok := s.refs[r.ID]; ok {
			canonical.State = RefRevoked
			canonical.UpdatedAt = now
		}
		r.State = RefRevoked
		r.UpdatedAt = now
	}
	att.State = AttachRevoked

	if _, err := s.appendChainEvent(EvtAttachmentRevoked, operator, map[string]any{
		"attachment_id": attID, "revocation_id": revID, "audit_id": auditID,
		"reference_count": len(refs),
	}); err != nil {
		return nil, err
	}

	// 4) 延迟清理判定：仅任务层引用且任务仍在运行时阻塞物理清理。
	runningTasks := make([]string, 0)
	triggerRef := ""
	for _, r := range refs {
		if r.Layer != LayerTask {
			continue
		}
		if task, ok := s.tasks[r.SourceID]; ok && task.Status == TaskRunning {
			runningTasks = append(runningTasks, task.ID)
			if triggerRef == "" {
				triggerRef = r.ID
			}
		}
	}
	runningTasks = uniqueSorted(runningTasks)

	record := &RevocationRecord{
		ID: revID, AuditID: auditID, AttachmentID: attID, Operator: operator,
		Reason: reason, Trigger: "manual_revoke", At: now,
		ReferenceIDs: refIDs, References: summaries,
	}
	marker := AuditMarker{AuditID: auditID, AttachmentID: attID, RevocationID: revID, At: now}

	result := &RevokeResult{Revocation: record, References: refs}
	pc := PendingCleanup{
		ID: NewID("PCL"), AttachmentID: attID, RevocationID: revID, AuditID: auditID,
		TriggerRefID: triggerRef, WaitingTasks: runningTasks,
		Status: "pending", CreatedAt: now, UpdatedAt: now,
	}

	if len(runningTasks) > 0 {
		// 仍参与运行任务：内容保留在 mock 块存储，清理入队并同步 JSON。
		result.PendingCleanup = &pc
		if _, err := s.appendChainEvent(EvtCleanupDeferred, operator, map[string]any{
			"pending_cleanup_id": pc.ID, "attachment_id": attID, "audit_id": auditID,
			"trigger_ref": triggerRef, "waiting_tasks": runningTasks,
			"note": "附件仍被运行中任务引用，延迟到任务结束后清理",
		}); err != nil {
			return nil, err
		}
	} else {
		// 没有运行任务占用：无需延迟，立即执行清理并留下完成证据。
		if err := s.blobs.Delete(attID); err != nil {
			return nil, err
		}
		cleanedAt := now
		pc.Status = "cleaned"
		pc.WaitingTasks = []string{}
		pc.BlobDeleted = true
		pc.CleanedAt = &cleanedAt
		att.State = AttachCleaned
		result.PendingCleanup = &pc
		if _, err := s.appendChainEvent(EvtCleanupCompleted, operator, map[string]any{
			"pending_cleanup_id": pc.ID, "attachment_id": attID, "audit_id": auditID,
			"blob_deleted": true, "immediate": true,
			"note": "无运行中任务引用，撤销后立即清理 mock 内容",
		}); err != nil {
			return nil, err
		}
	}

	// 5) 最小审计标识、撤权记录与延迟清理队列同步到 audit.json，并锚定证据链头。
	count, head := s.evidence.Head()
	if err := s.audit.Update(func(doc *AuditDocument) {
		doc.AuditMarkers = append(doc.AuditMarkers, marker)
		doc.Revocations = append(doc.Revocations, *record)
		upsertPendingCleanup(doc, pc)
		doc.Evidence = EvidenceRef{File: "evidence-chain.json", Count: count, HeadHash: head}
	}); err != nil {
		return nil, err
	}

	return result, nil
}

// upsertPendingCleanup 按 ID 插入或更新延迟清理条目。
func upsertPendingCleanup(doc *AuditDocument, pc PendingCleanup) {
	for i := range doc.PendingCleanups {
		if doc.PendingCleanups[i].ID == pc.ID {
			doc.PendingCleanups[i] = pc
			return
		}
	}
	doc.PendingCleanups = append(doc.PendingCleanups, pc)
}

// LatestMarker 返回某附件最近一次撤销的最小审计标识。
func (s *Service) LatestMarker(attachmentID string) *AuditMarker {
	doc := s.audit.Snapshot()
	var latest *AuditMarker
	for i := range doc.AuditMarkers {
		if doc.AuditMarkers[i].AttachmentID == attachmentID {
			m := doc.AuditMarkers[i]
			latest = &m
		}
	}
	return latest
}

func removeString(items []string, want string) []string {
	out := items[:0]
	for _, item := range items {
		if item != want {
			out = append(out, item)
		}
	}
	return out
}

func denial(kind error, attID, auditID, refID, reason string) *AccessDeniedError {
	return &AccessDeniedError{
		Kind: kind, AttachmentID: attID, AuditID: auditID, RefID: refID, Reason: reason,
	}
}
