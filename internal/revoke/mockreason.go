package revoke

import (
	"fmt"
	"strings"
	"time"
)

// MockIssuer 是本地 mock 授权中心的固定标识。
const MockIssuer = "local-mock-reason-authority"

// MockReasonRequest 是生成恢复授权理由所需的上下文。
type MockReasonRequest struct {
	Reference   *Reference
	Attachment  *Attachment
	Session     *Session
	Task        *Task
	RequestedBy string
	Hint        string
	Marker      *AuditMarker
	Clock       Clock
}

// MockReasonGrant 是本地 mock 模拟生成的恢复授权结论。
type MockReasonGrant struct {
	MockAuthzID    string        `json:"mock_authz_id"`
	Issuer         string        `json:"issuer"`
	Decision       string        `json:"decision"`
	Reason         string        `json:"reason"`
	ReasonTemplate string        `json:"reason_template"`
	ValidFor       time.Duration `json:"valid_for"`
	IssuedAt       time.Time     `json:"issued_at"`
	ExpiresAt      time.Time     `json:"expires_at"`
}

// MockReasonAuthority 是纯本地的 mock 授权/理由服务：不发起任何网络请求，
// 按引用所在层选择理由模板，结合附件、来源、审计标识与操作员提示生成理由，
// 并签发带有效期的 mock 授权号。
type MockReasonAuthority struct {
	clock Clock
}

// NewMockReasonAuthority 创建本地 mock 理由生成器。
func NewMockReasonAuthority(clock Clock) *MockReasonAuthority {
	if clock == nil {
		clock = SystemClock{}
	}
	return &MockReasonAuthority{clock: clock}
}

// Generate 模拟授权中心核验并生成恢复理由与授权凭证。
func (m *MockReasonAuthority) Generate(req MockReasonRequest) MockReasonGrant {
	now := m.clock.Now()
	validFor := 30 * time.Minute
	layerCN := LayerLabel(req.Reference.Layer)
	sourceDesc := describeSource(req)
	markerID := "（无审计标识）"
	if req.Marker != nil {
		markerID = req.Marker.AuditID
	}
	operator := strings.TrimSpace(req.RequestedBy)
	if operator == "" {
		operator = "未署名操作员"
	}
	hint := strings.TrimSpace(req.Hint)
	hintClause := ""
	if hint != "" {
		hintClause = fmt.Sprintf("操作员补充说明“%s”；", hint)
	}

	template := "reauth-" + string(req.Reference.Layer)
	reason := fmt.Sprintf(
		"本地 mock 授权中心 %s 模拟核验：附件《%s》（%s）在%s来源 %s 中的引用 %s 因撤销被阻断，"+
			"撤权最小审计标识 %s 与完整证据链保持可追溯；%s申请恢复人 %s 确认该引用仍属原业务上下文、"+
			"用途限定为该条引用的只读访问，且不扩散到其他已撤销引用。mock 策略判定符合重新授权条件，"+
			"据此生成恢复授权理由并签发授权 %s，有效期 %s，到期或任务结束后需再次授权并重新记录原因。",
		MockIssuer, req.Attachment.Name, req.Attachment.ID, layerCN, sourceDesc, req.Reference.ID,
		markerID, hintClause, operator, NewID("MOCK-AUTHZ"), validFor.String())

	return MockReasonGrant{
		MockAuthzID:    extractMockAuthzID(reason),
		Issuer:         MockIssuer,
		Decision:       "approved",
		Reason:         reason,
		ReasonTemplate: template,
		ValidFor:       validFor,
		IssuedAt:       now,
		ExpiresAt:      now.Add(validFor),
	}
}

// describeSource 生成引用来源的人类可读描述。
func describeSource(req MockReasonRequest) string {
	ref := req.Reference
	switch ref.Layer {
	case LayerAnswer:
		sessionTitle := ""
		if req.Session != nil {
			sessionTitle = "（会话《" + req.Session.Title + "》）"
		}
		snippet := ref.Context
		return fmt.Sprintf("回答 %s%s，引用上下文：%s", ref.SourceID, sessionTitle, snippet)
	case LayerSession:
		title := ""
		if req.Session != nil {
			title = "《" + req.Session.Title + "》"
		}
		return fmt.Sprintf("会话 %s%s，%s", ref.SourceID, title, ref.Context)
	case LayerTask:
		taskTitle := ""
		taskStatus := ""
		if req.Task != nil {
			taskTitle = "《" + req.Task.Title + "》"
			taskStatus = fmt.Sprintf("，任务状态=%s", req.Task.Status)
		}
		return fmt.Sprintf("任务 %s%s%s，%s", ref.SourceID, taskTitle, taskStatus, ref.Context)
	default:
		return fmt.Sprintf("来源 %s，%s", ref.SourceID, ref.Context)
	}
}

// extractMockAuthzID 从生成文本中取回授权号，保证记录与理由一致。
func extractMockAuthzID(reason string) string {
	const prefix = "签发授权 "
	idx := strings.Index(reason, prefix)
	if idx < 0 {
		return NewID("MOCK-AUTHZ")
	}
	rest := reason[idx+len(prefix):]
	end := strings.Index(rest, "，")
	if end < 0 {
		return strings.TrimSpace(rest)
	}
	return strings.TrimSpace(rest[:end])
}
