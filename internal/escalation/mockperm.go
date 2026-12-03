package escalation

import (
	"fmt"
	"sort"
	"sync"
	"time"
)

// MockPermission 是本地 mock 权限中心可供给的权限条目（权限目录）。
type MockPermission struct {
	ActionID     string   `json:"action_id"`
	ResourceType string   `json:"resource_type"`
	Operations   []string `json:"operations"`
	Description  string   `json:"description"`
}

// Grant 是审批通过后由本地 mock 下发的授权，严格绑定单个任务。
type Grant struct {
	ID        string     `json:"id"`
	TaskID    string     `json:"task_id"`
	RequestID string     `json:"request_id"`
	ActionID  string     `json:"action_id"`
	Scope     Scope      `json:"scope"`
	IssuedAt  time.Time  `json:"issued_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	Status    string     `json:"status"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
	Reason    string     `json:"revoke_reason,omitempty"`
}

// CheckResult 是一次权限判定结果。
type CheckResult struct {
	Allowed bool   `json:"allowed"`
	GrantID string `json:"grant_id,omitempty"`
	Reason  string `json:"reason"`
}

// ResourceCall 记录智能体对 mock 受控资源的实际访问。
type ResourceCall struct {
	At       time.Time `json:"at"`
	TaskID   string    `json:"task_id"`
	ActionID string    `json:"action_id"`
	URI      string    `json:"uri"`
}

// MockAuthority 是本地 mock 的权限供给方（PDP）兼受控资源后端，
// 不连接真实 IAM、网络或外部服务。
type MockAuthority struct {
	mu      sync.Mutex
	clock   Clock
	catalog []MockPermission
	grants  map[string]*Grant
	taskSet map[string]map[string]struct{}
	fs      map[string]string
	vault   map[string]string
	calls   []ResourceCall
}

// NewMockAuthority 构造带内置权限目录与 mock 受控资源的权限中心。
func NewMockAuthority(clock Clock) *MockAuthority {
	if clock == nil {
		clock = SystemClock{}
	}
	return &MockAuthority{
		clock: clock,
		catalog: []MockPermission{
			{
				ActionID:     "protected.read",
				ResourceType: "mock-fs",
				Operations:   []string{"read"},
				Description:  "读取本地 mock 文件后端中的受控文档（如简报模板）",
			},
			{
				ActionID:     "protected.read",
				ResourceType: "mock-vault",
				Operations:   []string{"read"},
				Description:  "读取本地 mock 密钥库中的任务凭证",
			},
			{
				ActionID:     "report.publish",
				ResourceType: "mock-api",
				Operations:   []string{"publish"},
				Description:  "调用本地 mock 报表服务发布简报（本演示不触发）",
			},
		},
		grants:  map[string]*Grant{},
		taskSet: map[string]map[string]struct{}{},
		fs: map[string]string{
			"mock-fs://protected/daily-brief-template.md": "# 每日运营简报模板\n\n日期：{{date}}\n一、核心指标：{{metrics}}\n二、异常与跟进：{{issues}}\n三、今日结论：{{summary}}\n",
		},
		vault: map[string]string{
			"mock-vault://secrets/daily-brief-token": "MOCK-TOKEN-9F3A-2026-1204-READONLY",
		},
	}
}

// Catalog 返回 mock 可供给的必要权限目录。
func (a *MockAuthority) Catalog() []MockPermission {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := append([]MockPermission(nil), a.catalog...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].ActionID != out[j].ActionID {
			return out[i].ActionID < out[j].ActionID
		}
		return out[i].ResourceType < out[j].ResourceType
	})
	return out
}

// Check 判定某任务上下文是否被允许执行指定动作/资源/操作。
// 只有状态 active、未过 TTL、且动作/范围/操作完全匹配的任务级授权才放行。
func (a *MockAuthority) Check(taskID, actionID, resource, operation string) CheckResult {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.clock.Now()
	for grantID := range a.taskSet[taskID] {
		g := a.grants[grantID]
		if g == nil {
			continue
		}
		if g.Status == GrantStatusActive && !now.Before(g.ExpiresAt) {
			g.Status = GrantStatusExpired
		}
		if g.Status != GrantStatusActive {
			continue
		}
		if g.ActionID != actionID {
			continue
		}
		if !containsString(g.Scope.Operations, operation) {
			continue
		}
		if !containsString(g.Scope.Resources, resource) {
			continue
		}
		return CheckResult{Allowed: true, GrantID: g.ID, Reason: "matched task-scoped grant"}
	}
	return CheckResult{
		Allowed: false,
		Reason:  fmt.Sprintf("no active task-scoped grant: task=%s action=%s resource=%s op=%s", taskID, actionID, resource, operation),
	}
}

// GrantFromRequest 在审批通过后下发任务级授权，TTL 取申请声明的最短期限。
func (a *MockAuthority) GrantFromRequest(req *EscalationRequest) *Grant {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.clock.Now()
	grant := &Grant{
		ID:        NewID("GRANT"),
		TaskID:    req.TaskID,
		RequestID: req.ID,
		ActionID:  req.Action.ID,
		Scope:     CloneScope(req.Scope),
		IssuedAt:  now,
		ExpiresAt: now.Add(req.MinDuration),
		Status:    GrantStatusActive,
	}
	a.grants[grant.ID] = grant
	if a.taskSet[grant.TaskID] == nil {
		a.taskSet[grant.TaskID] = map[string]struct{}{}
	}
	a.taskSet[grant.TaskID][grant.ID] = struct{}{}
	return grant
}

// RevokeTask 回收指定任务的全部授权，返回每条授权的回收结果。
// 任务结束时调用；已过 TTL 的授权标记为 expired 而非重复回收。
func (a *MockAuthority) RevokeTask(taskID, reason string) []GrantRevocation {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.clock.Now()
	results := make([]GrantRevocation, 0)
	for grantID := range a.taskSet[taskID] {
		g := a.grants[grantID]
		if g == nil {
			continue
		}
		item := GrantRevocation{
			GrantID:  g.ID,
			TaskID:   g.TaskID,
			ActionID: g.ActionID,
			Scope:    CloneScope(g.Scope),
			At:       now,
		}
		switch g.Status {
		case GrantStatusRevoked:
			item.Status = GrantStatusRevoked
			item.Detail = "授权此前已回收"
		case GrantStatusExpired:
			item.Status = GrantStatusExpired
			item.Detail = "授权已超过最短期限，自动失效"
		case GrantStatusActive:
			if !now.Before(g.ExpiresAt) {
				g.Status = GrantStatusExpired
				item.Status = GrantStatusExpired
				item.Detail = "授权已超过最短期限，自动失效"
			} else {
				revokedAt := now
				g.Status = GrantStatusRevoked
				g.RevokedAt = &revokedAt
				g.Reason = reason
				item.Status = GrantStatusRevoked
				item.Detail = reason
			}
		default:
			item.Status = GrantStatusFailed
			item.Detail = "未知授权状态: " + g.Status
		}
		results = append(results, item)
	}
	sort.Slice(results, func(i, j int) bool { return results[i].GrantID < results[j].GrantID })
	return results
}

// ExpireDue 把所有到达 TTL 的活跃授权标记为过期，返回新失效的回收明细。
func (a *MockAuthority) ExpireDue() []GrantRevocation {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.clock.Now()
	results := make([]GrantRevocation, 0)
	for _, g := range a.grants {
		if g.Status != GrantStatusActive || now.Before(g.ExpiresAt) {
			continue
		}
		g.Status = GrantStatusExpired
		results = append(results, GrantRevocation{
			GrantID:  g.ID,
			TaskID:   g.TaskID,
			ActionID: g.ActionID,
			Scope:    CloneScope(g.Scope),
			Status:   GrantStatusExpired,
			At:       now,
			Detail:   "到达申请的最短期限，TTL 兜底自动回收",
		})
	}
	sort.Slice(results, func(i, j int) bool { return results[i].GrantID < results[j].GrantID })
	return results
}

// Grants 返回全部授权的快照。
func (a *MockAuthority) Grants() []*Grant {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]*Grant, 0, len(a.grants))
	for _, g := range a.grants {
		cp := *g
		cp.Scope = CloneScope(g.Scope)
		if g.RevokedAt != nil {
			t := *g.RevokedAt
			cp.RevokedAt = &t
		}
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// ReadResource 从本地 mock 受控后端读取资源内容。
func (a *MockAuthority) ReadResource(uri string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch ResourceTypeOf(uri) {
	case "mock-fs":
		if content, ok := a.fs[uri]; ok {
			return content, nil
		}
	case "mock-vault":
		if secret, ok := a.vault[uri]; ok {
			return secret, nil
		}
	}
	return "", fmt.Errorf("%w: 本地 mock 中不存在资源 %s", ErrDenied, uri)
}

// LogCall 记录一次成功的受控资源访问。
func (a *MockAuthority) LogCall(taskID, actionID, uri string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls = append(a.calls, ResourceCall{At: a.clock.Now(), TaskID: taskID, ActionID: actionID, URI: uri})
}

// Calls 返回受控资源访问台账快照。
func (a *MockAuthority) Calls() []ResourceCall {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]ResourceCall(nil), a.calls...)
}
