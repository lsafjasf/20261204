package escalation

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestApproveIssuesTaskScopedGrant(t *testing.T) {
	base := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	clock := NewFixedClock(base)
	svc, auth, _ := newTestService(t, clock)

	req, _, err := svc.Submit(testInput(nil))
	if err != nil {
		t.Fatal(err)
	}
	approved, err := svc.Approve(req.ID, DecisionInput{DecidedBy: "reviewer-zhang", Note: "同意最小范围"})
	if err != nil {
		t.Fatalf("批准失败: %v", err)
	}
	if approved.Status != StatusApproved || approved.GrantID == "" || approved.Decision == nil {
		t.Fatalf("批准快照不完整: %+v", approved)
	}
	if approved.Decision.DecidedBy != "reviewer-zhang" {
		t.Fatalf("审批人未记录: %+v", approved.Decision)
	}

	spec := DemoSpec()
	for _, uri := range spec.Resources {
		check := auth.Check("TASK-UNIT-1", DemoActionID, uri, "read")
		if !check.Allowed || check.GrantID != approved.GrantID {
			t.Fatalf("本任务应放行 %s: %+v", uri, check)
		}
	}

	if check := auth.Check("TASK-OTHER", DemoActionID, DemoTokenURI, "read"); check.Allowed {
		t.Fatal("权限不得跨任务生效")
	}
	if check := auth.Check("TASK-UNIT-1", DemoActionID, DemoTokenURI, "write"); check.Allowed {
		t.Fatal("超出申请操作（read）必须拒绝")
	}
	if check := auth.Check("TASK-UNIT-1", "report.publish", DemoTokenURI, "read"); check.Allowed {
		t.Fatal("超出申请动作必须拒绝")
	}
	if check := auth.Check("TASK-UNIT-1", DemoActionID, "mock-vault://secrets/other", "read"); check.Allowed {
		t.Fatal("超出申请资源集合必须拒绝")
	}

	grants := auth.Grants()
	if len(grants) != 1 {
		t.Fatalf("应有 1 条授权，实际 %d", len(grants))
	}
	wantExpiry := base.Add(10 * time.Minute)
	if !grants[0].ExpiresAt.Equal(wantExpiry) || grants[0].Status != GrantStatusActive {
		t.Fatalf("授权 TTL/状态错误: expiry=%s status=%s want=%s", grants[0].ExpiresAt, grants[0].Status, wantExpiry)
	}

	if _, err := svc.Approve(req.ID, DecisionInput{}); !errors.Is(err, ErrNotPending) {
		t.Fatalf("重复批准应返回 ErrNotPending，得到 %v", err)
	}
	if _, err := svc.Approve("REQ-NOPE", DecisionInput{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("未知申请应返回 ErrNotFound，得到 %v", err)
	}
}

func TestRejectSignalsWaitingAgent(t *testing.T) {
	svc, _, _ := newTestService(t, SystemClock{})
	req, _, err := svc.Submit(testInput(nil))
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	waitErr := make(chan error, 1)
	go func() { waitErr <- req.Wait(ctx) }()

	time.Sleep(20 * time.Millisecond)
	if _, err := svc.Reject(req.ID, DecisionInput{DecidedBy: "reviewer-li", Note: "范围过大"}); err != nil {
		t.Fatalf("拒绝失败: %v", err)
	}
	if err := <-waitErr; err != nil {
		t.Fatalf("等待审批信号异常: %v", err)
	}
	got, err := svc.Get(req.ID)
	if err != nil || got.Status != StatusRejected {
		t.Fatalf("申请状态应为 rejected: %+v err=%v", got, err)
	}

	// 智能体在任务上下文中发起读取，申请被拒绝后应带着错误返回而不是挂起。
	agentCtx, agentCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer agentCancel()
	agent := &Agent{ID: "agent-unit", TaskID: "TASK-UNIT-2", Svc: svc, Auth: svc.Authority()}
	agentErr := make(chan error, 1)
	go func() {
		_, _, readErr := agent.ReadProtected(agentCtx, DemoSpec())
		agentErr <- readErr
	}()
	rejectID, err := waitPendingRequest(agentCtx, svc, "TASK-UNIT-2", DemoActionID, 2*time.Second)
	if err != nil {
		t.Fatalf("等待智能体申请超时: %v", err)
	}
	if _, err := svc.Reject(rejectID, DecisionInput{DecidedBy: "reviewer-li", Note: "范围过大"}); err != nil {
		t.Fatalf("拒绝智能体申请失败: %v", err)
	}
	select {
	case readErr := <-agentErr:
		if readErr == nil || !strings.Contains(readErr.Error(), "未获批准") {
			t.Fatalf("拒绝后智能体应返回未批准错误，实际: %v", readErr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("智能体在申请被拒绝后未返回")
	}
}

func TestEndTaskRevokesAndRecords(t *testing.T) {
	svc, auth, audit := newTestService(t, NewFixedClock(time.Now()))
	req, _, err := svc.Submit(testInput(nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Approve(req.ID, DecisionInput{}); err != nil {
		t.Fatal(err)
	}
	if !auth.Check("TASK-UNIT-1", DemoActionID, DemoTokenURI, "read").Allowed {
		t.Fatal("回收前应放行")
	}

	record, err := svc.EndTask("TASK-UNIT-1", "任务完成自动回收")
	if err != nil {
		t.Fatalf("EndTask 失败: %v", err)
	}
	if record.Trigger != TriggerTaskEnd || record.Result != RevokeResultSuccess {
		t.Fatalf("回收记录元数据错误: %+v", record)
	}
	if record.RevokedCount != 1 || record.ExpiredCount != 0 || record.FailedCount != 0 || len(record.Grants) != 1 {
		t.Fatalf("回收计数错误: %+v", record)
	}
	if record.Grants[0].Status != GrantStatusRevoked || record.Grants[0].GrantID == "" {
		t.Fatalf("单条回收结果错误: %+v", record.Grants[0])
	}
	if auth.Check("TASK-UNIT-1", DemoActionID, DemoTokenURI, "read").Allowed {
		t.Fatal("任务结束回收后权限必须立即失效")
	}

	snap := audit.Snapshot()
	if len(snap.Revocations) != 1 || snap.Revocations[0].ID != record.ID {
		t.Fatalf("回收结果未写入 JSON 审计: %+v", snap.Revocations)
	}

	// 重复回收同一任务：授权已是 revoked，结果仍可观测且不报错。
	again, err := svc.EndTask("TASK-UNIT-1", "再次触发回收")
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Grants) != 1 || again.Grants[0].Status != GrantStatusRevoked {
		t.Fatalf("重复回收结果异常: %+v", again.Grants)
	}
}

func TestTTLExpiryReapRecords(t *testing.T) {
	clock := NewFixedClock(time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC))
	svc, auth, audit := newTestService(t, clock)

	req, _, err := svc.Submit(testInput(func(in *SubmitInput) { in.MinDurationText = "1m" }))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Approve(req.ID, DecisionInput{}); err != nil {
		t.Fatal(err)
	}
	if !auth.Check("TASK-UNIT-1", DemoActionID, DemoTemplateURI, "read").Allowed {
		t.Fatal("TTL 内应放行")
	}

	clock.Advance(2 * time.Minute)
	records, err := svc.ReapExpired()
	if err != nil {
		t.Fatalf("ReapExpired 失败: %v", err)
	}
	if len(records) != 1 || records[0].Trigger != TriggerTTLExpiry || records[0].ExpiredCount != 1 {
		t.Fatalf("TTL 回收记录错误: %+v", records)
	}
	if auth.Check("TASK-UNIT-1", DemoActionID, DemoTemplateURI, "read").Allowed {
		t.Fatal("TTL 到期后必须拒绝")
	}
	snap := audit.Snapshot()
	if len(snap.Revocations) != 1 || snap.Revocations[0].Trigger != TriggerTTLExpiry {
		t.Fatalf("TTL 回收未入 JSON: %+v", snap.Revocations)
	}

	more, err := svc.ReapExpired()
	if err != nil || more != nil {
		t.Fatalf("无到期授权时应返回 nil, nil: more=%v err=%v", more, err)
	}
}

func TestAuditStoreReload(t *testing.T) {
	dir := t.TempDir()
	first, err := NewAuditStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.AddDuplicateReason(DuplicateReasonRecord{ID: "DUP-X", NewReason: "持久化理由"}); err != nil {
		t.Fatal(err)
	}
	second, err := NewAuditStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	snap := second.Snapshot()
	if len(snap.DuplicateReasons) != 1 || snap.DuplicateReasons[0].NewReason != "持久化理由" {
		t.Fatalf("审计文件重载失败: %+v", snap.DuplicateReasons)
	}
}

func TestScenarioEndToEnd(t *testing.T) {
	audit, err := NewAuditStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	clock := NewFixedClock(time.Now())
	svc := NewService(NewMockAuthority(clock), audit, clock)

	result, err := RunScenario(context.Background(), svc, ScenarioConfig{
		TaskID:      "TASK-E2E-001",
		AgentID:     "brief-agent",
		AutoApprove: true,
		Output:      discardWriter{},
	})
	if err != nil {
		t.Fatalf("端到端场景失败: %v", err)
	}
	if result.Request == nil || result.Request.Status != StatusApproved {
		t.Fatalf("申请未批准: %+v", result.Request)
	}
	if result.Request.MergeCount != 2 || len(result.Request.Reasons) != 3 {
		t.Fatalf("合并/理由数错误: merge=%d reasons=%d", result.Request.MergeCount, len(result.Request.Reasons))
	}
	if len(result.Resources) != 2 {
		t.Fatalf("应读取 2 份资源，实际 %d", len(result.Resources))
	}
	if !result.OtherTaskDenied {
		t.Fatal("跨任务隔离校验未通过")
	}
	if !result.PostRevokeDenied {
		t.Fatal("任务结束回收后复检应被拒绝")
	}
	if result.Revocation == nil || result.Revocation.RevokedCount != 1 {
		t.Fatalf("回收结果错误: %+v", result.Revocation)
	}
	snap := audit.Snapshot()
	if len(snap.DuplicateReasons) != 2 || len(snap.Revocations) != 1 {
		t.Fatalf("JSON 审计记录数错误: dup=%d rev=%d", len(snap.DuplicateReasons), len(snap.Revocations))
	}
	if snap.DuplicateReasons[1].NewReason != DemoDupReasonTwo {
		t.Fatal("最后一条新理由未完整保留")
	}
}

type discardWriter struct{}

func (discardWriter) Write(p []byte) (int, error) { return len(p), nil }
