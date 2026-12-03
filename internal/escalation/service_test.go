package escalation

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"
)

func newTestService(t *testing.T, clock Clock) (*Service, *MockAuthority, *AuditStore) {
	t.Helper()
	audit, err := NewAuditStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewAuditStore: %v", err)
	}
	auth := NewMockAuthority(clock)
	svc := NewService(auth, audit, clock)
	return svc, auth, audit
}

func testInput(mutate func(*SubmitInput)) SubmitInput {
	spec := DemoSpec()
	in := SubmitInput{
		TaskID:          "TASK-UNIT-1",
		AgentID:         "agent-unit",
		Action:          spec.Action,
		Scope:           spec.Scope(),
		MinDurationText: "10m",
		Reason:          DemoFirstReason,
		Source:          "unit-test",
	}
	if mutate != nil {
		mutate(&in)
	}
	return in
}

func TestSubmitValidation(t *testing.T) {
	svc, _, _ := newTestService(t, NewFixedClock(time.Now()))
	cases := []struct {
		name   string
		mutate func(*SubmitInput)
	}{
		{"空任务", func(in *SubmitInput) { in.TaskID = "  " }},
		{"空智能体", func(in *SubmitInput) { in.AgentID = "" }},
		{"空动作", func(in *SubmitInput) { in.Action.ID = "" }},
		{"空资源", func(in *SubmitInput) { in.Scope.Resources = nil }},
		{"空操作", func(in *SubmitInput) { in.Scope.Operations = nil }},
		{"空期限", func(in *SubmitInput) { in.MinDurationText = "" }},
		{"坏期限", func(in *SubmitInput) { in.MinDurationText = "十分钟" }},
		{"零期限", func(in *SubmitInput) { in.MinDurationText = "0s" }},
		{"负期限", func(in *SubmitInput) { in.MinDurationText = "-5m" }},
		{"超上限", func(in *SubmitInput) { in.MinDurationText = "48h" }},
		{"空理由", func(in *SubmitInput) { in.Reason = "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := svc.Submit(testInput(tc.mutate)); !errors.Is(err, ErrInvalidRequest) {
				t.Fatalf("期望 ErrInvalidRequest，得到 %v", err)
			}
		})
	}
}

func TestDuplicateMergeRetainsReasonsAndAudit(t *testing.T) {
	base := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	clock := NewFixedClock(base)
	svc, _, audit := newTestService(t, clock)

	first, merged, err := svc.Submit(testInput(nil))
	if err != nil {
		t.Fatalf("首次提交失败: %v", err)
	}
	if merged {
		t.Fatal("首次申请不应被标记为合并")
	}

	second, merged, err := svc.Submit(testInput(func(in *SubmitInput) {
		in.Reason = "补充理由：范围已二次核对"
		in.Source = "agent.recheck"
	}))
	if err != nil {
		t.Fatalf("重复提交失败: %v", err)
	}
	if !merged || second.ID != first.ID {
		t.Fatalf("重复申请应合并到同一单: merged=%v id=%s first=%s", merged, second.ID, first.ID)
	}
	if second.MergeCount != 1 || len(second.Reasons) != 2 {
		t.Fatalf("合并计数/理由数错误: merge=%d reasons=%d", second.MergeCount, len(second.Reasons))
	}
	if second.Reasons[1].Reason != "补充理由：范围已二次核对" {
		t.Fatalf("新理由未保留: %q", second.Reasons[1].Reason)
	}

	clock.Advance(time.Minute)
	third, merged, err := svc.Submit(testInput(func(in *SubmitInput) {
		in.Reason = DemoDupReasonTwo
		in.Source = "agent.schedule-update"
	}))
	if err != nil {
		t.Fatalf("第二次重复提交失败: %v", err)
	}
	if !merged || third.MergeCount != 2 || len(third.Reasons) != 3 {
		t.Fatalf("第二次合并状态错误: merged=%v merge=%d reasons=%d", merged, third.MergeCount, len(third.Reasons))
	}

	snap := audit.Snapshot()
	if len(snap.DuplicateReasons) != 2 {
		t.Fatalf("JSON 审计应有 2 条重复理由，实际 %d", len(snap.DuplicateReasons))
	}
	if snap.DuplicateReasons[0].NewReason != "补充理由：范围已二次核对" ||
		snap.DuplicateReasons[1].NewReason != DemoDupReasonTwo {
		t.Fatalf("审计中的重复理由内容/顺序错误: %+v", snap.DuplicateReasons)
	}
	if snap.DuplicateReasons[1].MergeCount != 2 || snap.DuplicateReasons[1].RequestID != first.ID {
		t.Fatalf("审计记录关联错误: %+v", snap.DuplicateReasons[1])
	}

	raw, err := os.ReadFile(audit.Path())
	if err != nil {
		t.Fatalf("读取审计文件失败: %v", err)
	}
	var doc AuditDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("audit.json 不是合法 JSON: %v", err)
	}
	if len(doc.DuplicateReasons) != 2 || len(doc.Revocations) != 0 {
		t.Fatalf("audit.json 内容不符合预期: dup=%d rev=%d", len(doc.DuplicateReasons), len(doc.Revocations))
	}
}

func TestDedupScopesByTaskActionAndScope(t *testing.T) {
	svc, _, _ := newTestService(t, NewFixedClock(time.Now()))
	first, _, err := svc.Submit(testInput(nil))
	if err != nil {
		t.Fatal(err)
	}

	otherTask, merged, err := svc.Submit(testInput(func(in *SubmitInput) {
		in.TaskID = "TASK-OTHER"
	}))
	if err != nil || merged || otherTask.ID == first.ID {
		t.Fatalf("跨任务相同需求不应合并: merged=%v err=%v", merged, err)
	}

	widerScope, merged, err := svc.Submit(testInput(func(in *SubmitInput) {
		in.Scope.Resources = append(in.Scope.Resources, "mock-fs://protected/extra.md")
	}))
	if err != nil || merged || widerScope.ID == first.ID {
		t.Fatalf("范围不同不应合并: merged=%v err=%v", merged, err)
	}

	reordered, merged, err := svc.Submit(testInput(func(in *SubmitInput) {
		in.Scope.Resources = []string{DemoTokenURI, DemoTemplateURI}
	}))
	if err != nil || !merged || reordered.ID != first.ID {
		t.Fatalf("资源顺序不同应视为同一范围并合并: merged=%v err=%v", merged, err)
	}
}
