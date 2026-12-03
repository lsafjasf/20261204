package escalation

import (
	"context"
	"fmt"
	"io"
)

// Agent 是发现权限不足并发起提权的智能体，所有权限检查都携带当前任务 ID。
type Agent struct {
	ID     string
	TaskID string
	Svc    *Service
	Auth   *MockAuthority
	Out    io.Writer
}

// ProtectedReadSpec 描述智能体需要执行的受控读动作及其最小范围。
type ProtectedReadSpec struct {
	Action        TargetAction
	Resources     []string
	Operations    []string
	DurationText  string
	InitialReason string
}

// Scope 按规格推导最小必要范围，资源类型取首个资源的 URI scheme。
func (s ProtectedReadSpec) Scope() Scope {
	operations := append([]string(nil), s.Operations...)
	if len(operations) == 0 {
		operations = []string{"read"}
	}
	resourceType := "unknown"
	if len(s.Resources) > 0 {
		resourceType = ResourceTypeOf(s.Resources[0])
	}
	return Scope{
		ResourceType: resourceType,
		Resources:    append([]string(nil), s.Resources...),
		Operations:   operations,
	}
}

// CheckAccess 对范围内每个资源做一次任务级权限判定。
func (a *Agent) CheckAccess(spec ProtectedReadSpec) []CheckResult {
	op := "read"
	if len(spec.Operations) > 0 {
		op = spec.Operations[0]
	}
	results := make([]CheckResult, 0, len(spec.Resources))
	for _, resource := range spec.Resources {
		results = append(results, a.Auth.Check(a.TaskID, spec.Action.ID, resource, op))
	}
	return results
}

func allAllowed(results []CheckResult) bool {
	for _, result := range results {
		if !result.Allowed {
			return false
		}
	}
	return len(results) > 0
}

func agentLog(w io.Writer, format string, args ...any) {
	if w == nil {
		return
	}
	fmt.Fprintf(w, format+"\n", args...)
}

// EnsurePermission 先检查现有任务授权；不足时生成提权申请并等待审批结论。
// 审批通过后再次校验，确保 mock 权限中心确实下发了匹配的任务级授权。
func (a *Agent) EnsurePermission(ctx context.Context, spec ProtectedReadSpec) (*EscalationRequest, error) {
	if allAllowed(a.CheckAccess(spec)) {
		return nil, nil
	}
	req, merged, err := a.Svc.Submit(SubmitInput{
		TaskID:          a.TaskID,
		AgentID:         a.ID,
		Action:          spec.Action,
		Scope:           spec.Scope(),
		MinDurationText: spec.DurationText,
		Reason:          spec.InitialReason,
		Source:          "agent.detect-denied",
	})
	if err != nil {
		return nil, err
	}
	if merged {
		agentLog(a.Out, "   智能体: 同一权限需求的重复申请已合并到 %s（累计合并 %d 次，新理由已保留）", req.ID, req.MergeCount)
	} else {
		agentLog(a.Out, "   智能体: 检测到权限不足，已生成提权申请 %s（目标动作=%s，最短期限=%s）",
			req.ID, req.Action.ID, req.MinDurationText)
	}

	if err := req.Wait(ctx); err != nil {
		return req, err
	}
	if req.Status != StatusApproved {
		note := ""
		if req.Decision != nil {
			note = req.Decision.Note
		}
		return req, fmt.Errorf("提权申请 %s 未获批准（状态=%s，意见=%q）", req.ID, req.Status, note)
	}
	if !allAllowed(a.CheckAccess(spec)) {
		return req, fmt.Errorf("%w: 申请已批准但 mock 任务级校验仍未放行", ErrDenied)
	}
	return req, nil
}

// ReadProtected 确保权限后执行目标动作：读取 mock 受控资源。
func (a *Agent) ReadProtected(ctx context.Context, spec ProtectedReadSpec) (map[string]string, *EscalationRequest, error) {
	req, err := a.EnsurePermission(ctx, spec)
	if err != nil {
		return nil, req, err
	}
	content := make(map[string]string, len(spec.Resources))
	for _, uri := range spec.Resources {
		value, err := a.Auth.ReadResource(uri)
		if err != nil {
			return content, req, err
		}
		a.Auth.LogCall(a.TaskID, spec.Action.ID, uri)
		content[uri] = value
	}
	return content, req, nil
}

// ReportDuplicate 模拟智能体在等待审批期间再次检测到同一权限缺口，
// 提交带新理由的重复申请；服务端负责合并并保留新理由。
func (a *Agent) ReportDuplicate(spec ProtectedReadSpec, reason, source string) (*EscalationRequest, bool, error) {
	return a.Svc.Submit(SubmitInput{
		TaskID:          a.TaskID,
		AgentID:         a.ID,
		Action:          spec.Action,
		Scope:           spec.Scope(),
		MinDurationText: spec.DurationText,
		Reason:          reason,
		Source:          source,
	})
}
