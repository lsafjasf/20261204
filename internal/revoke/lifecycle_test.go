package revoke

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixedTestClock() *FixedClock {
	return NewFixedClock(time.Date(2026, 12, 4, 10, 0, 0, 0, time.FixedZone("CST", 8*3600)))
}

func TestDelayedCleanupWaitsForRunningTaskAndDrains(t *testing.T) {
	svc := newTestService(t)
	res, err := svc.RevokeAttachment(DemoAttachmentID, RevokeInput{Operator: "op", Reason: "撤销"})
	if err != nil {
		t.Fatal(err)
	}
	pc := res.PendingCleanup
	if pc == nil || pc.Status != "pending" || len(pc.WaitingTasks) != 1 || pc.WaitingTasks[0] != DemoTaskRunning {
		t.Fatalf("延迟清理条目异常: %+v", pc)
	}
	if !svc.blobs.Exists(DemoAttachmentID) {
		t.Fatal("延迟清理期间 mock 内容必须保留")
	}

	// 已完成任务不能结束运行中附件的清理等待。
	if _, err := svc.FinishTask(DemoTaskDone); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("结束已完成任务应返回 ErrInvalidInput，实际: %v", err)
	}
	if _, err := svc.FinishTask("TASK-MISSING"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("结束未知任务应 ErrNotFound，实际: %v", err)
	}
	if svc.AuditSnapshot().PendingCleanups[0].Status != "pending" {
		t.Fatal("错误的任务结束不应改变清理状态")
	}

	finish, err := svc.FinishTask(DemoTaskRunning)
	if err != nil {
		t.Fatalf("FinishTask: %v", err)
	}
	if len(finish.Cleaned) != 1 || finish.Cleaned[0] != DemoAttachmentID || len(finish.CompletedPCLs) != 1 {
		t.Fatalf("清理结果异常: %+v", finish)
	}
	if svc.blobs.Exists(DemoAttachmentID) {
		t.Fatal("任务结束后 mock 块文件应被删除")
	}
	doc := svc.AuditSnapshot()
	got := doc.PendingCleanups[0]
	if got.Status != "cleaned" || !got.BlobDeleted || got.CleanedAt == nil {
		t.Fatalf("audit.json 清理条目应同步 cleaned: %+v", got)
	}
	att, _ := svc.GetAttachment(DemoAttachmentID)
	if att.State != AttachCleaned {
		t.Errorf("附件状态应为 cleaned，实际 %s", att.State)
	}
	if _, err := svc.ReadAttachment(DemoAttachmentID, ReadOptions{}); !errors.Is(err, ErrAttachmentCleaned) {
		t.Fatalf("清理后读取应返回 ErrAttachmentCleaned，实际: %v", err)
	}
}

func TestDelayedCleanupWaitsForAllRunningTasks(t *testing.T) {
	svc := newTestService(t)
	now := svc.now()
	svc.mu.Lock()
	svc.tasks["TASK-EXTRA-RUN"] = &Task{
		ID: "TASK-EXTRA-RUN", Title: "第二个运行任务", AgentID: "other-agent",
		Status: TaskRunning, AttachmentIDs: []string{DemoAttachmentID}, CreatedAt: now, UpdatedAt: now,
	}
	extraRef := &Reference{
		ID: "REF-EXTRA-TASK", AttachmentID: DemoAttachmentID, Layer: LayerTask,
		SourceID: "TASK-EXTRA-RUN", TaskID: "TASK-EXTRA-RUN",
		Context: "额外运行任务引用", State: RefActive, CreatedAt: now, UpdatedAt: now,
	}
	svc.refs[extraRef.ID] = extraRef
	svc.refOrder = append(svc.refOrder, extraRef.ID)
	svc.edgeIndex[edgeKey(LayerTask, "TASK-EXTRA-RUN", DemoAttachmentID)] = extraRef.ID
	svc.mu.Unlock()

	res, err := svc.RevokeAttachment(DemoAttachmentID, RevokeInput{Reason: "多运行任务"})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.PendingCleanup.WaitingTasks; len(got) != 2 {
		t.Fatalf("应等待两个运行任务，实际 %v", got)
	}

	first, err := svc.FinishTask(DemoTaskRunning)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Cleaned) != 0 || first.StillWaiting[DemoAttachmentID] == nil {
		t.Fatalf("第一个任务结束后不应清理: %+v", first)
	}
	if !svc.blobs.Exists(DemoAttachmentID) {
		t.Fatal("仍有运行任务时内容必须保留")
	}

	second, err := svc.FinishTask("TASK-EXTRA-RUN")
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Cleaned) != 1 {
		t.Fatalf("最后任务结束后应清理，实际 %+v", second)
	}
	if svc.blobs.Exists(DemoAttachmentID) {
		t.Fatal("全部任务结束后块文件应删除")
	}
}

func TestImmediateCleanupWithoutRunningTask(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(dir, fixedTestClock())
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte("only-session-and-answer references")
	uri, err := svc.blobs.Put("ATT-SOLO", raw)
	if err != nil {
		t.Fatal(err)
	}
	now := svc.now()
	svc.mu.Lock()
	svc.attachments["ATT-SOLO"] = &Attachment{ID: "ATT-SOLO", Name: "solo.txt", Kind: "txt", Size: len(raw), BlobURI: uri, State: AttachAvailable, CreatedAt: now}
	svc.attachmentOrder = append(svc.attachmentOrder, "ATT-SOLO")
	svc.sessions["SES-SOLO"] = &Session{ID: "SES-SOLO", Title: "单会话", AttachmentIDs: []string{"ATT-SOLO"}, CreatedAt: now}
	svc.answers["ANS-SOLO"] = &Answer{ID: "ANS-SOLO", SessionID: "SES-SOLO", Snippet: "回答引用", AttachmentIDs: []string{"ATT-SOLO"}, CreatedAt: now}
	r1 := &Reference{ID: "REF-SOLO-SES", AttachmentID: "ATT-SOLO", Layer: LayerSession, SourceID: "SES-SOLO", SessionID: "SES-SOLO", State: RefActive, CreatedAt: now, UpdatedAt: now}
	r2 := &Reference{ID: "REF-SOLO-ANS", AttachmentID: "ATT-SOLO", Layer: LayerAnswer, SourceID: "ANS-SOLO", SessionID: "SES-SOLO", State: RefActive, CreatedAt: now, UpdatedAt: now}
	for _, r := range []*Reference{r1, r2} {
		svc.refs[r.ID] = r
		svc.refOrder = append(svc.refOrder, r.ID)
		svc.edgeIndex[edgeKey(r.Layer, r.SourceID, r.AttachmentID)] = r.ID
	}
	svc.mu.Unlock()

	res, err := svc.RevokeAttachment("ATT-SOLO", RevokeInput{Reason: "无运行任务"})
	if err != nil {
		t.Fatal(err)
	}
	pc := res.PendingCleanup
	if pc.Status != "cleaned" || !pc.BlobDeleted {
		t.Fatalf("无运行任务应立即清理: %+v", pc)
	}
	if svc.blobs.Exists("ATT-SOLO") {
		t.Fatal("立即清理后块文件应不存在")
	}
}

func TestEvidenceChainCompleteAndTamperDetected(t *testing.T) {
	svc := newTestService(t)
	if _, err := RunScenario(context.Background(), svc, ScenarioConfig{Auto: true, Output: discardWriter{}}); err != nil {
		t.Fatalf("RunScenario: %v", err)
	}
	if err := svc.VerifyEvidence(); err != nil {
		t.Fatalf("完整场景后证据链应校验通过: %v", err)
	}
	events := svc.EvidenceEvents()
	wantTypes := map[string]bool{
		EvtRevocationRequested: false, EvtReferencesFound: false, EvtAttachmentRevoked: false,
		EvtAccessDenied: false, EvtCleanupDeferred: false, EvtReferenceReauth: false,
		EvtAccessAllowed: false, EvtTaskFinished: false, EvtCleanupCompleted: false,
	}
	for _, e := range events {
		if _, ok := wantTypes[e.Type]; ok {
			wantTypes[e.Type] = true
		}
	}
	for typ, seen := range wantTypes {
		if !seen {
			t.Errorf("证据链缺少事件类型 %s", typ)
		}
	}
	if len(events) < 12 {
		t.Errorf("证据链事件数过少: %d", len(events))
	}

	tampered := append([]Event(nil), events...)
	tampered[2].Type = EvtAccessAllowed
	if VerifyChain(tampered) == nil {
		t.Fatal("篡改事件类型后 VerifyChain 必须失败")
	}
}

func TestJSONPersistenceReloadAndNoContentLeak(t *testing.T) {
	dir := t.TempDir()
	svc1, err := NewService(dir, fixedTestClock())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc1.SeedDemoWorld(); err != nil {
		t.Fatal(err)
	}
	if _, err := RunScenario(context.Background(), svc1, ScenarioConfig{Auto: true, Output: discardWriter{}}); err != nil {
		t.Fatalf("RunScenario: %v", err)
	}

	auditRaw, err := os.ReadFile(filepath.Join(dir, "audit.json"))
	if err != nil {
		t.Fatalf("audit.json 应存在: %v", err)
	}
	chainRaw, err := os.ReadFile(filepath.Join(dir, "evidence-chain.json"))
	if err != nil {
		t.Fatalf("evidence-chain.json 应存在: %v", err)
	}
	for _, raw := range [][]byte{auditRaw, chainRaw} {
		if strings.Contains(string(raw), DemoContentSecret) {
			t.Fatal("JSON 证据/审计文件不得包含附件正文机密标记")
		}
	}
	if !strings.Contains(string(auditRaw), `"audit_markers"`) || !strings.Contains(string(auditRaw), `"pending_cleanups"`) {
		t.Fatal("audit.json 必须同步最小审计标识与延迟清理队列")
	}
	if _, err := os.Stat(filepath.Join(dir, "blobs", DemoAttachmentID+".blob")); !os.IsNotExist(err) {
		t.Fatalf("完整场景清理后 blob 应删除，stat err=%v", err)
	}

	svc2, err := NewService(dir, fixedTestClock())
	if err != nil {
		t.Fatal(err)
	}
	doc := svc2.AuditSnapshot()
	if len(doc.AuditMarkers) != 1 || len(doc.Revocations) != 1 || len(doc.Reauthorizations) != 1 {
		t.Fatalf("重载后记录数量异常: markers=%d rev=%d reauth=%d",
			len(doc.AuditMarkers), len(doc.Revocations), len(doc.Reauthorizations))
	}
	if len(doc.PendingCleanups) != 1 || doc.PendingCleanups[0].Status != "cleaned" {
		t.Fatalf("重载后清理队列状态异常: %+v", doc.PendingCleanups)
	}
	if err := svc2.VerifyEvidence(); err != nil {
		t.Fatalf("重载后证据链校验失败: %v", err)
	}
	if len(svc2.EvidenceEvents()) != len(svc1.EvidenceEvents()) {
		t.Fatal("重载后事件数应一致")
	}
}

func TestRunScenarioHappyPath(t *testing.T) {
	svc := newTestService(t)
	res, err := RunScenario(context.Background(), svc, ScenarioConfig{Auto: true, Output: discardWriter{}})
	if err != nil {
		t.Fatalf("RunScenario: %v", err)
	}
	if !res.ChainOK || !res.RestoredReadOK || !res.OtherRefDenied || !res.PostCleanupDenied {
		t.Fatalf("场景关键断言未全部满足: %+v", res)
	}
	if res.DenialAuditID == "" || res.Reauth == nil || res.Finish == nil {
		t.Fatalf("场景结果缺少关键记录: %+v", res)
	}
}

type discardWriter struct{}

func (discardWriter) Write(p []byte) (int, error) { return len(p), nil }
