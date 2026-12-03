package recovery

import (
	"fmt"
	"hash/fnv"
	"time"
)

// 本文件为本地 mock：历史修复方案、回归判断、受影响请求与动作执行
// 均在本地模拟，不访问真实模型服务。

// historyFix 是 mock 的历史修复方案。
type historyFix struct {
	ErrorCode string
	Action    ActionKind
	Title     string
	Detail    string
	Risk      string
}

// mockHistory 是内置的历史修复方案库。
var mockHistory = []historyFix{
	{ErrorCode: "RATE_LIMIT", Action: ActionRetry, Title: "退避后重试", Detail: "按指数退避重试原模型调用，最多 3 次。", Risk: "low"},
	{ErrorCode: "RATE_LIMIT", Action: ActionDegrade, Title: "降级到轻量模型", Detail: "切换至 qps 配额更高的轻量模型继续服务。", Risk: "medium"},
	{ErrorCode: "TIMEOUT", Action: ActionRetry, Title: "缩短超时重试", Detail: "降低 max_tokens 后重试，避免长尾超时。", Risk: "low"},
	{ErrorCode: "TIMEOUT", Action: ActionDegrade, Title: "降级到缓存兜底", Detail: "返回最近成功的缓存结果，保障接口可用。", Risk: "medium"},
	{ErrorCode: "BAD_OUTPUT", Action: ActionRollback, Title: "回滚提示词版本", Detail: "回滚到上一版已验证的提示词模板。", Risk: "low"},
	{ErrorCode: "BAD_OUTPUT", Action: ActionRetry, Title: "带校验重试", Detail: "重试并对输出做 schema 校验，失败即放弃。", Risk: "medium"},
	{ErrorCode: "SERVER_ERROR", Action: ActionRollback, Title: "回滚模型版本", Detail: "回滚到上一稳定的模型版本。", Risk: "medium"},
	{ErrorCode: "SERVER_ERROR", Action: ActionDegrade, Title: "降级到备用模型", Detail: "切换至备用模型承载流量。", Risk: "medium"},
}

// MockHistoryFixes 返回某错误码的 mock 历史修复方案。
func MockHistoryFixes(errorCode string) []historyFix {
	var out []historyFix
	for _, h := range mockHistory {
		if h.ErrorCode == errorCode {
			out = append(out, h)
		}
	}
	return out
}

// MockRegressionCheck 是本地 mock 回归判断：基于错误码与动作做确定性判定，
// 返回 "pass" / "warn" / "unknown"。
func MockRegressionCheck(errorCode string, action ActionKind) string {
	h := fnv.New32a()
	h.Write([]byte(errorCode + ":" + string(action)))
	switch h.Sum32() % 10 {
	case 0, 1:
		return "warn"
	case 2:
		return "unknown"
	default:
		return "pass"
	}
}

// MockAffectedRequests 是本地 mock 的受影响请求列表。
func MockAffectedRequests(ev ErrorEvent) []AffectedRequest {
	h := fnv.New32a()
	h.Write([]byte(ev.Code + ev.Model))
	n := int(h.Sum32()%3) + 2 // 2~4 条
	out := make([]AffectedRequest, 0, n)
	statuses := []string{"failed", "degraded", "pending"}
	for i := 0; i < n; i++ {
		out = append(out, AffectedRequest{
			ID:       fmt.Sprintf("req-%s-%d", ev.Model, 1000+i),
			Endpoint: "/v1/chat/completions",
			Status:   statuses[i%len(statuses)],
		})
	}
	return out
}

// MockExecute 在本地 mock 执行恢复动作（重试/降级/回滚）。
// 结果对同一 (错误码, 动作) 确定：大部分成功，个别组合失败，便于演示效果记录。
func MockExecute(ev ErrorEvent, action ActionKind) Execution {
	h := fnv.New32a()
	h.Write([]byte("exec:" + ev.Code + ":" + string(action)))
	ok := h.Sum32()%5 != 0 // 80% 成功
	outcome, detail := "succeeded", ""
	switch action {
	case ActionRetry:
		detail = "mock: 已按退避策略重试模型调用"
	case ActionDegrade:
		detail = "mock: 已切换到备用模型/兜底结果"
	case ActionRollback:
		detail = "mock: 已回滚到上一可用版本"
	}
	if !ok {
		outcome = "failed"
		detail += "，但 mock 执行失败"
	} else {
		detail += "，mock 执行成功"
	}
	return Execution{
		Action:     action,
		Outcome:    outcome,
		Detail:     detail,
		ExecutedAt: time.Now(),
	}
}
