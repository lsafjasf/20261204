package revoke

import (
	"fmt"
	"strings"
)

// ReadAttachment 按当前撤销/清理状态执行访问控制：
// 未撤销可直接读取；已撤销时仅当携带“已重新授权恢复”的引用标识才放行，
// 其余新访问一律拒绝并在证据链留痕，拒绝响应携带最小审计标识；
// 延迟清理完成后内容不可读（410 语义由 Web 层映射）。
func (s *Service) ReadAttachment(attID string, opts ReadOptions) (*Content, error) {
	attID = strings.TrimSpace(attID)
	caller := strings.TrimSpace(opts.Caller)
	if caller == "" {
		caller = "anonymous"
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	att, ok := s.attachments[attID]
	if !ok {
		return nil, fmt.Errorf("%w: 附件 %s", ErrNotFound, attID)
	}
	marker := s.latestMarkerIDLocked(attID)

	if att.State == AttachCleaned || !s.blobs.Exists(attID) {
		_, _ = s.appendChainEvent(EvtAccessDenied, caller, map[string]any{
			"attachment_id": attID, "audit_id": marker, "ref_id": opts.ViaRefID,
			"reason": "attachment payload cleaned by delayed cleanup",
		})
		return nil, denial(ErrAttachmentCleaned, attID, marker, opts.ViaRefID,
			"附件内容已在任务结束后延迟清理，仅保留审计标识与引用元数据")
	}

	if att.State == AttachRevoked {
		if refID := strings.TrimSpace(opts.ViaRefID); refID != "" {
			ref, ok := s.refs[refID]
			if ok && ref.AttachmentID == attID && ref.State == RefRestored {
				raw, err := s.blobs.Get(attID)
				if err != nil {
					return nil, fmt.Errorf("读取 mock 附件内容失败: %w", err)
				}
				_, _ = s.appendChainEvent(EvtAccessAllowed, caller, map[string]any{
					"attachment_id": attID, "audit_id": marker, "ref_id": ref.ID,
					"via": "reauthorized_reference",
				})
				cp := *att
				return &Content{
					Attachment: &cp, BlobURI: att.BlobURI,
					Content: string(raw), AuthorizedVia: ref.ID,
				}, nil
			}
			reason := "引用未重新授权或不属于该附件"
			if ok {
				reason = fmt.Sprintf("引用 %s 当前状态=%s，需先重新授权", refID, ref.State)
			}
			_, _ = s.appendChainEvent(EvtAccessDenied, caller, map[string]any{
				"attachment_id": attID, "audit_id": marker, "ref_id": refID,
				"reason": reason,
			})
			return nil, denial(ErrAccessRevoked, attID, marker, refID, reason)
		}
		_, _ = s.appendChainEvent(EvtAccessDenied, caller, map[string]any{
			"attachment_id": attID, "audit_id": marker,
			"reason": "附件已撤销且未携带恢复授权引用，阻止新访问",
		})
		return nil, denial(ErrAccessRevoked, attID, marker, "",
			"附件引用已撤销，所有新访问被阻止；如需恢复请对具体引用重新授权")
	}

	raw, err := s.blobs.Get(attID)
	if err != nil {
		return nil, fmt.Errorf("读取 mock 附件内容失败: %w", err)
	}
	cp := *att
	return &Content{Attachment: &cp, BlobURI: att.BlobURI, Content: string(raw)}, nil
}

// ReauthorizeReference 恢复一条已撤销引用：调用本地 mock 授权中心生成理由与
// mock 授权凭证，记录 ReauthorizationRecord 并写入 JSON 与证据链。
func (s *Service) ReauthorizeReference(refID string, in ReauthInput) (*ReauthorizationRecord, error) {
	refID = strings.TrimSpace(refID)
	requestedBy := strings.TrimSpace(in.RequestedBy)
	if requestedBy == "" {
		requestedBy = "未署名操作员"
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	ref, ok := s.refs[refID]
	if !ok {
		return nil, fmt.Errorf("%w: 引用 %s", ErrNotFound, refID)
	}
	if ref.State == RefRestored {
		return nil, fmt.Errorf("%w: 引用 %s 已恢复，重复恢复需先再次撤销", ErrNotRevoked, refID)
	}
	if ref.State != RefRevoked {
		return nil, fmt.Errorf("%w: 引用 %s 当前状态=%s，仅撤销后的引用可重新授权", ErrNotRevoked, refID, ref.State)
	}
	att, ok := s.attachments[ref.AttachmentID]
	if !ok {
		return nil, fmt.Errorf("%w: 引用关联附件 %s", ErrNotFound, ref.AttachmentID)
	}

	var session *Session
	if ref.SessionID != "" {
		session = s.sessions[ref.SessionID]
	}
	var task *Task
	if ref.TaskID != "" {
		task = s.tasks[ref.TaskID]
	}
	markerID := s.latestMarkerIDLocked(ref.AttachmentID)
	markerPtr := s.LatestMarker(ref.AttachmentID)

	grant := s.mockAuth.Generate(MockReasonRequest{
		Reference: ref, Attachment: att, Session: session, Task: task,
		RequestedBy: requestedBy, Hint: in.Hint, Marker: markerPtr, Clock: s.clock,
	})

	now := s.now()
	rec := &ReauthorizationRecord{
		ID: NewID("REAUTH"), ReferenceID: ref.ID, AttachmentID: att.ID,
		Layer: ref.Layer, SourceID: ref.SourceID, RequestedBy: requestedBy,
		Hint: strings.TrimSpace(in.Hint), Reason: grant.Reason,
		MockAuthzID: grant.MockAuthzID, MockIssuer: grant.Issuer,
		ReasonTemplate: grant.ReasonTemplate, ValidFor: grant.ValidFor.String(), At: grant.IssuedAt,
	}

	ref.State = RefRestored
	ref.UpdatedAt = now

	if _, err := s.appendChainEvent(EvtReferenceReauth, requestedBy, map[string]any{
		"reauthorization_id": rec.ID, "reference_id": ref.ID,
		"attachment_id": att.ID, "layer": string(ref.Layer), "source_id": ref.SourceID,
		"mock_authz_id": grant.MockAuthzID, "reason_template": grant.ReasonTemplate,
		"reason": grant.Reason, "audit_id": markerID,
	}); err != nil {
		return nil, err
	}

	count, head := s.evidence.Head()
	if err := s.audit.Update(func(doc *AuditDocument) {
		doc.Reauthorizations = append(doc.Reauthorizations, *rec)
		doc.Evidence = EvidenceRef{File: "evidence-chain.json", Count: count, HeadHash: head}
	}); err != nil {
		return nil, err
	}
	return rec, nil
}

// latestMarkerIDLocked 返回附件最近审计标识（调用方持服务锁）。
func (s *Service) latestMarkerIDLocked(attID string) string {
	doc := s.audit.Snapshot()
	latest := ""
	for i := range doc.AuditMarkers {
		if doc.AuditMarkers[i].AttachmentID == attID {
			latest = doc.AuditMarkers[i].AuditID
		}
	}
	return latest
}
