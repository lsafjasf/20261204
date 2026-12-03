package revoke

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
)

// 演示脚本使用的固定文案。
const (
	DemoRevokeOperator = "合规运营·周岚"
	DemoRevokeReason   = "用户发起附件引用撤销：需求规格含未发布商业信息，按隐私合规要求撤回该附件在回答、会话与任务中的全部引用"
	DemoReauthOperator = "报告负责人·陈默"
	DemoReauthHint     = "竞品报告仍需引用第 3 章撤销口径作为验收对照，仅恢复该条 AI 回答引用，只读、30 分钟有效"
)

// ScenarioConfig 控制端到端演示脚本；回调为空时直接调用领域服务，
// 入口在有 HTTP 服务时可注入走真实 API 的回调。
type ScenarioConfig struct {
	Output      io.Writer
	Auto        bool
	Revoke      func(ctx context.Context, attID string) (*RevokeResult, error)
	Reauthorize func(ctx context.Context, refID string) (*ReauthorizationRecord, error)
	FinishTask  func(ctx context.Context, taskID string) (*TaskFinishResult, error)
}

// ScenarioResult 汇总脚本各阶段结果，供入口打印与测试断言。
type ScenarioResult struct {
	Manual            bool
	World             *DemoWorld
	Found             []*Reference
	Revoke            *RevocationRecord
	RevokePending     *PendingCleanup
	DenialAuditID     string
	Reauth            *ReauthorizationRecord
	RestoredReadOK    bool
	RestoredBytes     int
	OtherRefDenied    bool
	Finish            *TaskFinishResult
	PostCleanupDenied bool
	ChainOK           bool
	EventCount        int
	MarkerCount       int
	CleanupCount      int
}

// RunScenario 执行完整闭环：播种 -> 基线读取 -> 三层查找 -> 撤销 ->
// 阻止新访问 -> 延迟清理入队 -> mock 理由重新授权 -> 恢复引用可读 ->
// 任务结束清理 -> 清理后不可读 -> 证据链校验。
func RunScenario(ctx context.Context, svc *Service, cfg ScenarioConfig) (*ScenarioResult, error) {
	if cfg.Output == nil {
		cfg.Output = io.Discard
	}
	out := cfg.Output
	logf := func(format string, args ...any) { fmt.Fprintf(out, format+"\n", args...) }
	check := func(cond bool, msg string) error {
		if !cond {
			return fmt.Errorf("演示断言失败: %s", msg)
		}
		return nil
	}

	revokeFn := cfg.Revoke
	if revokeFn == nil {
		revokeFn = func(_ context.Context, attID string) (*RevokeResult, error) {
			return svc.RevokeAttachment(attID, RevokeInput{Operator: DemoRevokeOperator, Reason: DemoRevokeReason})
		}
	}
	reauthFn := cfg.Reauthorize
	if reauthFn == nil {
		reauthFn = func(_ context.Context, refID string) (*ReauthorizationRecord, error) {
			return svc.ReauthorizeReference(refID, ReauthInput{RequestedBy: DemoReauthOperator, Hint: DemoReauthHint})
		}
	}
	finishFn := cfg.FinishTask
	if finishFn == nil {
		finishFn = func(_ context.Context, taskID string) (*TaskFinishResult, error) {
			return svc.FinishTask(taskID)
		}
	}

	world, err := svc.SeedDemoWorld()
	if err != nil {
		return nil, err
	}
	result := &ScenarioResult{World: world}

	logf("== 1. 播种演示世界：附件 %s《%s》，2 个会话 / 2 条回答 / 2 个任务 ==", DemoAttachmentID, DemoAttachmentName)
	baseline, err := svc.ReadAttachment(DemoAttachmentID, ReadOptions{Caller: "demo-agent:baseline"})
	if err != nil {
		return nil, fmt.Errorf("撤销前基线读取应成功: %w", err)
	}
	firstLine := strings.SplitN(strings.TrimSpace(baseline.Content), "\n", 2)[0]
	logf("   基线读取成功：%d 字节，首行：%s", len(baseline.Content), firstLine)

	logf("== 2. 沿回答、会话、任务三层查找附件 %s 的全部引用 ==", DemoAttachmentID)
	found := svc.FindReferences(DemoAttachmentID)
	result.Found = found
	if err := check(len(found) == 5, fmt.Sprintf("应找到 5 条引用，实际 %d", len(found))); err != nil {
		return result, err
	}
	counts := map[Layer]int{}
	for _, r := range found {
		counts[r.Layer]++
		logf("   [%s] %s -> %s（来源 %s）：%s", LayerLabel(r.Layer), r.ID, r.State, r.SourceID, r.Context)
	}
	if err := check(counts[LayerAnswer] == 2 && counts[LayerSession] == 1 && counts[LayerTask] == 2,
		"三层引用数量应为 回答2/会话1/任务2"); err != nil {
		return result, err
	}

	if !cfg.Auto {
		result.Manual = true
		logf("== 人工模式：世界与引用已就绪，请到引用页执行撤销/重新授权/任务结束 ==")
		return result, nil
	}

	logf("== 3. 执行附件引用撤销（Go 1.24 标准库服务同一用例路径） ==")
	revokeRes, err := revokeFn(ctx, DemoAttachmentID)
	if err != nil {
		return result, fmt.Errorf("撤销失败: %w", err)
	}
	result.Revoke = revokeRes.Revocation
	result.RevokePending = revokeRes.PendingCleanup
	logf("   撤权记录 %s，最小审计标识 %s，覆盖引用 %d 条",
		result.Revoke.ID, result.Revoke.AuditID, len(result.Revoke.ReferenceIDs))

	logf("== 4. 撤销后阻止新访问：不带恢复引用读取附件 ==")
	_, err = svc.ReadAttachment(DemoAttachmentID, ReadOptions{Caller: "demo-agent:after-revoke"})
	var denied *AccessDeniedError
	if !errors.As(err, &denied) || !errors.Is(err, ErrAccessRevoked) {
		return result, fmt.Errorf("撤销后读取必须被 ErrAccessRevoked 拒绝，实际: %v", err)
	}
	result.DenialAuditID = denied.AuditID
	logf("   已拒绝新访问（HTTP 映射 403），响应携带最小审计标识 %s：%s", denied.AuditID, denied.Reason)
	if err := check(denied.AuditID == result.Revoke.AuditID, "拒绝响应审计标识必须与撤权标记一致"); err != nil {
		return result, err
	}

	logf("== 5. 延迟清理判定：运行中任务 %s 仍引用附件 ==", DemoTaskRunning)
	pc := result.RevokePending
	if err := check(pc != nil && pc.Status == "pending", "应生成 pending 延迟清理条目"); err != nil {
		return result, err
	}
	if err := check(len(pc.WaitingTasks) == 1 && pc.WaitingTasks[0] == DemoTaskRunning,
		fmt.Sprintf("等待任务应仅为 %s，实际 %v（已完成任务 %s 不阻塞）", DemoTaskRunning, pc.WaitingTasks, DemoTaskDone)); err != nil {
		return result, err
	}
	if err := check(svc.blobs.Exists(DemoAttachmentID), "延迟清理阶段 mock 内容必须仍在"); err != nil {
		return result, err
	}
	logf("   延迟清理条目 %s 状态=pending，等待任务=%v；mock 块文件保留；已完成任务 %s 不阻塞清理",
		pc.ID, pc.WaitingTasks, DemoTaskDone)

	return runRestoreAndCleanup(ctx, svc, result, logf, check, reauthFn, finishFn)
}
