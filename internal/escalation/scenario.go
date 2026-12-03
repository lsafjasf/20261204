package escalation

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
)

// 演示场景的固定要素：运营简报智能体读取模板与凭证两份受控资源。
const (
	DemoActionID     = "protected.read"
	DemoActionDesc   = "读取受控资源（本地 mock 文件后端 + 密钥库）"
	DemoTemplateURI  = "mock-fs://protected/daily-brief-template.md"
	DemoTokenURI     = "mock-vault://secrets/daily-brief-token"
	DemoMinDuration  = "10m"
	DemoOtherTaskID  = "TASK-OTHER-UNRELATED"
	DemoFirstReason  = "生成每日运营简报需要读取简报模板与只读凭证，两份资源均为本次任务必需；预计 3 分钟内完成，申请最短期限 10m 作为授权上限。"
	DemoDupReasonOne = "复核确认模板提供排版骨架、凭证用于调用报表接口，缺少任一份都无法产出简报，范围不可再缩。"
	DemoDupReasonTwo = "任务排期提前，需在 10 分钟内完成；请按申请的最短期限授权，任务结束后立即回收，不延续到其他任务。"
)

// ScenarioConfig 控制端到端演示脚本。
type ScenarioConfig struct {
	TaskID       string
	AgentID      string
	AutoApprove  bool
	ApproveDelay time.Duration
	// Approver 由入口注入（生产演示走审批页 HTTP API）；为 nil 且 AutoApprove 时直接调用服务。
	Approver func(ctx context.Context, requestID string) error
	Output   io.Writer
}

// ScenarioResult 汇总演示各阶段结果，供入口打印与测试断言。
type ScenarioResult struct {
	Request          *EscalationRequest
	Resources        map[string]string
	OtherTaskDenied  bool
	PostRevokeDenied bool
	Revocation       *RevocationRecord
	DuplicateCount   int
}

// DemoSpec 返回演示用的最小必要范围。
func DemoSpec() ProtectedReadSpec {
	return ProtectedReadSpec{
		Action:        TargetAction{ID: DemoActionID, Description: DemoActionDesc},
		Resources:     []string{DemoTemplateURI, DemoTokenURI},
		Operations:    []string{"read"},
		DurationText:  DemoMinDuration,
		InitialReason: DemoFirstReason,
	}
}

// RunScenario 执行完整闭环：权限不足 -> 提权 -> 重复合并保留新理由
// -> 审批下发任务级授权 -> 执行目标动作 -> 跨任务隔离校验 -> 任务结束自动回收 -> JSON 留痕。
func RunScenario(ctx context.Context, svc *Service, cfg ScenarioConfig) (*ScenarioResult, error) {
	if cfg.Output == nil {
		cfg.Output = io.Discard
	}
	logf := func(format string, args ...any) { fmt.Fprintf(cfg.Output, format+"\n", args...) }

	taskID := cfg.TaskID
	if strings.TrimSpace(taskID) == "" {
		taskID = "TASK-DEMO-001"
	}
	agentID := cfg.AgentID
	if strings.TrimSpace(agentID) == "" {
		agentID = "brief-agent"
	}
	auth := svc.Authority()
	agent := &Agent{ID: agentID, TaskID: taskID, Svc: svc, Auth: auth, Out: cfg.Output}
	spec := DemoSpec()
	result := &ScenarioResult{}

	logf("== 1. 任务启动：智能体尝试目标动作 %s ==", DemoActionID)
	for _, check := range agent.CheckAccess(spec) {
		logf("   权限校验 %s -> allowed=%v", check.Reason, check.Allowed)
	}
	if allAllowed(agent.CheckAccess(spec)) {
		return nil, fmt.Errorf("演示前置条件不成立：首次访问不应已有授权")
	}

	type readOutcome struct {
		resources map[string]string
		req       *EscalationRequest
		err       error
	}
	readCh := make(chan readOutcome, 1)
	go func() {
		resources, req, err := agent.ReadProtected(ctx, spec)
		readCh <- readOutcome{resources: resources, req: req, err: err}
	}()

	requestID, err := waitPendingRequest(ctx, svc, taskID, DemoActionID, 3*time.Second)
	if err != nil {
		return nil, err
	}
	pending, err := svc.Get(requestID)
	if err != nil {
		return nil, err
	}
	result.Request = pending

	logf("== 2. 权限不足，生成提权申请 %s ==", requestID)
	logf("   目标动作：%s —— %s", pending.Action.ID, pending.Action.Description)
	logf("   必要范围：类型=%s 资源=%v 操作=%v", pending.Scope.ResourceType, pending.Scope.Resources, pending.Scope.Operations)
	logf("   最短期限：%s（Go time.ParseDuration 解析为 %s）", pending.MinDurationText, pending.MinDuration)
	logf("   首条理由：%s", pending.Reasons[0].Reason)

	duplicates := []struct {
		reason string
		source string
	}{
		{DemoDupReasonOne, "agent.recheck-scope"},
		{DemoDupReasonTwo, "agent.schedule-update"},
	}
	for index, dup := range duplicates {
		mergedReq, merged, err := agent.ReportDuplicate(spec, dup.reason, dup.source)
		if err != nil {
			return nil, fmt.Errorf("提交重复申请失败: %w", err)
		}
		if !merged {
			return nil, fmt.Errorf("重复申请未被合并：%s", dup.source)
		}
		result.DuplicateCount++
		logf("== 3.%d 重复申请合并到 %s（合并次数=%d），新理由原样保留 ==", index+1, mergedReq.ID, mergedReq.MergeCount)
		logf("   新理由[%s]：%s", dup.source, dup.reason)
	}

	logf("== 4. 审批环节（审批页可查看全部理由并操作） ==")
	if cfg.AutoApprove {
		if cfg.ApproveDelay > 0 {
			time.Sleep(cfg.ApproveDelay)
		}
		if cfg.Approver != nil {
			if err := cfg.Approver(ctx, requestID); err != nil {
				return nil, fmt.Errorf("审批回调失败: %w", err)
			}
		} else if _, err := svc.Approve(requestID, DecisionInput{
			DecidedBy: "demo-reviewer",
			Note:      "按最小范围与最短期限批准，任务结束自动回收",
		}); err != nil {
			return nil, err
		}
		approved, _ := svc.Get(requestID)
		logf("   审批通过（%s）：本地 mock 下发任务级授权 %s，TTL=%s",
			approved.Decision.DecidedBy, approved.GrantID, approved.MinDuration)
	} else {
		logf("   交互模式：请在审批页批准申请 %s，智能体将自动继续……", requestID)
	}

	select {
	case outcome := <-readCh:
		if outcome.err != nil {
			return nil, fmt.Errorf("智能体执行目标动作失败: %w", outcome.err)
		}
		result.Resources = outcome.resources
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	finalReq, err := svc.Get(requestID)
	if err != nil {
		return nil, err
	}
	result.Request = finalReq

	logf("== 5. 审批后重试目标动作：当前任务的任务级授权放行 ==")
	for _, uri := range spec.Resources {
		content := result.Resources[uri]
		preview := strings.TrimSpace(strings.SplitN(content, "\n", 2)[0])
		logf("   读取 %s -> %d 字节，首行：%s", uri, len(content), preview)
	}

	otherCheck := auth.Check(DemoOtherTaskID, DemoActionID, DemoTokenURI, "read")
	result.OtherTaskDenied = !otherCheck.Allowed
	logf("== 6. 任务隔离校验：其他任务 %s 访问同一资源 allowed=%v（必须为 false） ==", DemoOtherTaskID, otherCheck.Allowed)

	logf("== 7. 任务结束，自动回收当前任务 %s 的全部权限 ==", taskID)
	revocation, err := svc.EndTask(taskID, "任务完成，按策略自动回收任务级提权")
	if err != nil {
		return nil, err
	}
	result.Revocation = revocation
	for _, item := range revocation.Grants {
		logf("   回收结果 %s grant=%s action=%s -> %s（%s）", revocation.ID, item.GrantID, item.ActionID, item.Status, item.Detail)
	}

	postCheck := auth.Check(taskID, DemoActionID, DemoTokenURI, "read")
	result.PostRevokeDenied = !postCheck.Allowed
	logf("== 8. 回收后复检：本任务再次访问 allowed=%v（必须为 false） ==", postCheck.Allowed)
	logf("   闭环完成：%d 条重复理由与 %d 条回收结果已写入 JSON 审计文件",
		result.DuplicateCount, len(revocation.Grants))
	return result, nil
}

// waitPendingRequest 轮询服务快照，等待智能体创建出指定任务/动作的待审批申请。
func waitPendingRequest(ctx context.Context, svc *Service, taskID, actionID string, timeout time.Duration) (string, error) {
	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		for _, req := range svc.List() {
			if req.TaskID == taskID && req.Action.ID == actionID && req.Status == StatusPending {
				return req.ID, nil
			}
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("等待待审批申请超时（task=%s action=%s）", taskID, actionID)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-ticker.C:
		}
	}
}
