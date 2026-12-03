package revoke

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	clock := NewFixedClock(time.Date(2026, 12, 4, 10, 0, 0, 0, time.FixedZone("CST", 8*3600)))
	svc, err := NewService(t.TempDir(), clock)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	if _, err := svc.SeedDemoWorld(); err != nil {
		t.Fatalf("SeedDemoWorld: %v", err)
	}
	return svc
}

func TestDemoWorldFindsReferencesAcrossThreeLayers(t *testing.T) {
	svc := newTestService(t)
	refs := svc.FindReferences(DemoAttachmentID)
	if len(refs) != 5 {
		t.Fatalf("期望 5 条引用，实际 %d: %+v", len(refs), refs)
	}
	want := map[string]struct {
		layer   Layer
		source  string
		session string
		task    string
	}{
		DemoRefAnswer1:  {LayerAnswer, DemoAnswerA1, DemoSessionKB, ""},
		DemoRefAnswer2:  {LayerAnswer, DemoAnswerA2, DemoSessionOps, ""},
		DemoRefSession:  {LayerSession, DemoSessionKB, DemoSessionKB, ""},
		DemoRefTaskRun:  {LayerTask, DemoTaskRunning, "", DemoTaskRunning},
		DemoRefTaskDone: {LayerTask, DemoTaskDone, "", DemoTaskDone},
	}
	got := map[string]*Reference{}
	var answerN, sessionN, taskN int
	for _, r := range refs {
		got[r.ID] = r
		switch r.Layer {
		case LayerAnswer:
			answerN++
		case LayerSession:
			sessionN++
		case LayerTask:
			taskN++
		}
	}
	if answerN != 2 || sessionN != 1 || taskN != 2 {
		t.Fatalf("分层计数错误: answer=%d session=%d task=%d", answerN, sessionN, taskN)
	}
	for id, w := range want {
		r, ok := got[id]
		if !ok {
			t.Errorf("缺少引用 %s", id)
			continue
		}
		if r.Layer != w.layer || r.SourceID != w.source || r.SessionID != w.session || r.TaskID != w.task {
			t.Errorf("引用 %s 定位错误: %+v，期望 %+v", id, r, w)
		}
		if r.State != RefActive {
			t.Errorf("引用 %s 初始状态应为 active，实际 %s", id, r.State)
		}
	}
	views := svc.ReferenceViews(DemoAttachmentID)
	if len(views) != 5 || views[0].Layer != LayerAnswer {
		t.Fatalf("引用视图应按 回答→会话→任务 排序，实际首条 layer=%s len=%d", views[0].Layer, len(views))
	}
	if views[0].SessionTitle == "" {
		t.Error("回答视图应带所属会话标题")
	}
}

func TestRevokeFansOutBlocksAccessAndKeepsMarker(t *testing.T) {
	svc := newTestService(t)
	res, err := svc.RevokeAttachment(DemoAttachmentID, RevokeInput{
		Operator: "测试操作员", Reason: "测试撤销原因：合规下架",
	})
	if err != nil {
		t.Fatalf("RevokeAttachment: %v", err)
	}
	rec := res.Revocation
	if !strings.HasPrefix(rec.AuditID, "AUD-") || len(rec.AuditID) != 12 {
		t.Errorf("最小审计标识格式异常: %q", rec.AuditID)
	}
	if !strings.HasPrefix(rec.ID, "REV-") || len(rec.ReferenceIDs) != 5 {
		t.Fatalf("撤权记录异常: %+v", rec)
	}
	if rec.Operator != "测试操作员" || rec.Reason != "测试撤销原因：合规下架" {
		t.Errorf("撤权记录操作人/原因未保存: %+v", rec)
	}

	for _, r := range svc.ListReferences() {
		if r.AttachmentID == DemoAttachmentID && r.State != RefRevoked {
			t.Errorf("引用 %s 状态应为 revoked，实际 %s", r.ID, r.State)
		}
	}
	att, err := svc.GetAttachment(DemoAttachmentID)
	if err != nil || att.State != AttachRevoked {
		t.Fatalf("附件状态应为 revoked: att=%+v err=%v", att, err)
	}

	_, err = svc.ReadAttachment(DemoAttachmentID, ReadOptions{Caller: "tester"})
	var denied *AccessDeniedError
	if !errors.As(err, &denied) || !errors.Is(err, ErrAccessRevoked) {
		t.Fatalf("撤销后读取必须返回 ErrAccessRevoked，实际: %v", err)
	}
	if denied.AuditID != rec.AuditID {
		t.Errorf("拒绝响应审计标识 %s 与撤权标记 %s 不一致", denied.AuditID, rec.AuditID)
	}

	doc := svc.AuditSnapshot()
	if len(doc.AuditMarkers) != 1 || doc.AuditMarkers[0].AuditID != rec.AuditID {
		t.Fatalf("audit.json 应保留 1 个最小审计标识: %+v", doc.AuditMarkers)
	}
	if doc.Evidence.Count < 3 || doc.Evidence.HeadHash == "" {
		t.Errorf("审计文档应锚定证据链头: %+v", doc.Evidence)
	}

	if _, err := svc.RevokeAttachment(DemoAttachmentID, RevokeInput{Reason: "再次撤销"}); !errors.Is(err, ErrAlreadyRevoked) {
		t.Errorf("重复撤销应返回 ErrAlreadyRevoked，实际: %v", err)
	}
	if _, err := svc.RevokeAttachment("ATT-MISSING", RevokeInput{Reason: "x"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("撤销未知附件应返回 ErrNotFound，实际: %v", err)
	}
	if _, err := svc.RevokeAttachment(DemoAttachmentID, RevokeInput{Reason: "  "}); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("空原因应返回 ErrInvalidInput，实际: %v", err)
	}
}

func TestReauthorizeUsesMockReasonAndRestoresSingleReference(t *testing.T) {
	svc := newTestService(t)
	if _, err := svc.ReauthorizeReference(DemoRefAnswer1, ReauthInput{}); !errors.Is(err, ErrNotRevoked) {
		t.Fatalf("未撤销的引用不应可恢复，实际: %v", err)
	}
	if _, err := svc.ReauthorizeReference("REF-NOPE", ReauthInput{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("未知引用应 ErrNotFound，实际: %v", err)
	}

	if _, err := svc.RevokeAttachment(DemoAttachmentID, RevokeInput{Operator: "op", Reason: "撤销"}); err != nil {
		t.Fatal(err)
	}
	rec, err := svc.ReauthorizeReference(DemoRefAnswer1, ReauthInput{
		RequestedBy: DemoReauthOperator, Hint: "仅恢复该回答引用",
	})
	if err != nil {
		t.Fatalf("ReauthorizeReference: %v", err)
	}
	if rec.MockIssuer != MockIssuer || !strings.HasPrefix(rec.MockAuthzID, "MOCK-AUTHZ-") {
		t.Errorf("mock 授权信息异常: %+v", rec)
	}
	for _, want := range []string{"本地 mock 授权中心", DemoAttachmentName, rec.MockAuthzID, DemoRefAnswer1} {
		if !strings.Contains(rec.Reason, want) {
			t.Errorf("mock 理由应包含 %q，实际理由: %s", want, rec.Reason)
		}
	}
	ref, _ := svc.GetReference(DemoRefAnswer1)
	if ref.State != RefRestored {
		t.Errorf("引用状态应为 restored，实际 %s", ref.State)
	}

	content, err := svc.ReadAttachment(DemoAttachmentID, ReadOptions{ViaRefID: DemoRefAnswer1})
	if err != nil {
		t.Fatalf("持恢复引用读取应成功: %v", err)
	}
	if !strings.Contains(content.Content, DemoContentSecret) || content.AuthorizedVia != DemoRefAnswer1 {
		t.Errorf("恢复读取内容/授权经由异常: via=%s", content.AuthorizedVia)
	}

	if _, err := svc.ReadAttachment(DemoAttachmentID, ReadOptions{ViaRefID: DemoRefAnswer2}); !errors.Is(err, ErrAccessRevoked) {
		t.Errorf("未恢复的其他引用仍应被拒绝，实际: %v", err)
	}
	if _, err := svc.ReadAttachment(DemoAttachmentID, ReadOptions{}); !errors.Is(err, ErrAccessRevoked) {
		t.Errorf("无引用上下文仍应被拒绝，实际: %v", err)
	}
	if _, err := svc.ReauthorizeReference(DemoRefAnswer1, ReauthInput{}); !errors.Is(err, ErrNotRevoked) {
		t.Errorf("重复恢复应返回 ErrNotRevoked，实际: %v", err)
	}
	doc := svc.AuditSnapshot()
	if len(doc.Reauthorizations) != 1 || doc.Reauthorizations[0].MockAuthzID != rec.MockAuthzID {
		t.Fatalf("恢复授权记录未同步 JSON: %+v", doc.Reauthorizations)
	}
}
