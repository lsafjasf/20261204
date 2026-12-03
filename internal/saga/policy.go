package saga

import "fmt"

// ReversibilityPolicy decides whether a completed step can be undone
// automatically and, if not, what a human operator should do.
// In this project the policy is a local mock rather than a remote service.
type ReversibilityPolicy interface {
	Classify(step Step) (Reversibility, string)
}

// MockPolicy is an in-memory policy table.
type MockPolicy struct {
	// ManualAdvice maps tool name -> human handling suggestion.
	// Presence in this map marks the tool as irreversible.
	ManualAdvice map[string]string
}

func NewMockPolicy() *MockPolicy {
	return &MockPolicy{ManualAdvice: map[string]string{
		"send_email":        "邮件已发出无法撤回：联系客户说明情况，并在 CRM 登记人工跟进",
		"send_sms":          "短信已送达无法撤回：客服外呼解释，并核对客户账单",
		"dispatch_shipper":  "货物已交承运商：发起线下拦截/退回工单，联系仓储确认召回",
		"issue_certificate": "凭证已对外签发：走作废/红冲流程，联系合规团队备案",
	}}
}

func (p *MockPolicy) Classify(step Step) (Reversibility, string) {
	if advice, ok := p.ManualAdvice[step.Tool]; ok {
		return Irreversible, advice
	}
	if step.CompensateTool == "" {
		return Irreversible, fmt.Sprintf("工具 %s 未配置自动补偿动作，需人工核查副作用", step.Tool)
	}
	return Reversible, ""
}
