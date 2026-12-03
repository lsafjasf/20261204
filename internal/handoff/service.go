// Package handoff 编排一次执行者切换（交接）：把结构化上下文与未完成动作
// 交给新代理，转移副作用租约（保证同一副作用不被两个代理同时负责），
// 生成带回执的切换记录并持久化到 JSON 文件。
package handoff

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/lsafjasf/20261204/internal/lease"
	"github.com/lsafjasf/20261204/internal/model"
	"github.com/lsafjasf/20261204/internal/router"
	"github.com/lsafjasf/20261204/internal/store"
	"github.com/lsafjasf/20261204/mock"
)

// DefaultLeaseTTL 是切换后副作用租约的默认有效期。
const DefaultLeaseTTL = 30 * time.Minute

// 切换原因代码（保留原因时使用稳定代码，明细放 Detail）。
const (
	ReasonHealthDegraded     = "health_degraded"
	ReasonCostOptimization   = "cost_optimization"
	ReasonCapabilityOverlap  = "capability_overlap"
	ReasonPermissionRequired = "permission_required"
	ReasonLoadBalance        = "load_balance"
	ReasonManual             = "manual"
)

// ValidationError 表示请求不合法（HTTP 400）。
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// ConflictError 表示切换因副作用归属冲突无法完成（HTTP 409）。
type ConflictError struct{ Msg string }

func (e *ConflictError) Error() string { return e.Msg }

// NoExecutorError 表示路由层找不到合格执行者（HTTP 422）。
type NoExecutorError struct{ Msg string }

func (e *NoExecutorError) Error() string { return e.Msg }

// Request 是一次切换请求，携带结构化上下文与未完成动作。
type Request struct {
	Task              model.Task               `json:"task"`
	FromAgentID       string                   `json:"from_agent_id"`
	ToAgentID         string                   `json:"to_agent_id"`
	Reason            model.SwitchReason       `json:"switch_reason"`
	Context           model.HandoffContext     `json:"handoff_context"`
	UnfinishedActions []model.UnfinishedAction `json:"unfinished_actions"`
}

// Result 是切换结果：带回执的记录与路由决策明细。
type Result struct {
	Record   *model.SwitchRecord    `json:"record"`
	Decision *model.RoutingDecision `json:"routing,omitempty"`
}

// Service 是切换编排服务。
type Service struct {
	reg    *mock.Registry
	router *router.Router
	leases *lease.Manager
	store  *store.Store
	ttl    time.Duration
	now    func() time.Time
}

// Option 配置 Service。
type Option func(*Service)

// WithLeaseTTL 设置副作用租约有效期。
func WithLeaseTTL(ttl time.Duration) Option {
	return func(s *Service) { s.ttl = ttl }
}

// WithClock 注入时钟。
func WithClock(now func() time.Time) Option {
	return func(s *Service) { s.now = now }
}

// New 创建切换服务。
func New(reg *mock.Registry, rt *router.Router, lm *lease.Manager, st *store.Store, opts ...Option) *Service {
	s := &Service{
		reg:    reg,
		router: rt,
		leases: lm,
		store:  st,
		ttl:    DefaultLeaseTTL,
		now:    time.Now,
	}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Store 暴露底层存储（HTTP 层查询记录用）。
func (s *Service) Store() *store.Store { return s.store }

// Leases 暴露租约管理器。
func (s *Service) Leases() *lease.Manager { return s.leases }

// Router 暴露路由层。
func (s *Service) Router() *router.Router { return s.router }

func (s *Service) nowUTC() time.Time { return s.now().UTC() }

// Switch 执行一次完整切换。
func (s *Service) Switch(req Request) (*Result, error) {
	if err := validateRequest(req); err != nil {
		return nil, err
	}
	from, ok := s.reg.Agent(req.FromAgentID)
	if !ok {
		return nil, &ValidationError{Msg: "来源执行者不存在: " + req.FromAgentID}
	}

	decision := s.router.Route(req.Task, map[string]bool{req.FromAgentID: true})
	toID := req.ToAgentID
	if toID == "" {
		if decision.SelectedAgentID == "" {
			return nil, &NoExecutorError{Msg: "路由层没有可接替的合格执行者"}
		}
		toID = decision.SelectedAgentID
	}
	to, ok := s.reg.Agent(toID)
	if !ok {
		return nil, &ValidationError{Msg: "目标执行者不存在: " + toID}
	}
	if toID == req.FromAgentID {
		return nil, &ValidationError{Msg: "目标执行者不能与来源执行者相同"}
	}
	if req.ToAgentID != "" {
		// 显式指定目标时，仍要求它通过路由硬门槛（样本/权限/健康/预算）。
		if !candidateEligible(decision, toID) {
			reason := candidateReason(decision, toID)
			return nil, &NoExecutorError{Msg: fmt.Sprintf("目标执行者 %s 不满足路由条件: %s", toID, reason)}
		}
	}

	now := s.nowUTC()
	recordID := newID("SW", now)
	receiptID := newID("RCPT", now)
	reason := req.Reason
	if reason.Code == "" {
		reason.Code = ReasonManual
	}

	actions := normalizeActions(req.UnfinishedActions, req.Task.ID, toID, recordID, now)

	// 原子转移所有带副作用键的动作租约；失败则回滚已完成的转移。
	transferred := make([]model.SideEffectLease, 0)
	keys := uniqueSideEffectKeys(actions)
	for _, key := range keys {
		l, err := s.leases.Transfer(key, req.FromAgentID, toID, "switch:"+recordID, s.ttl)
		if err != nil {
			s.rollbackLeases(transferred, req.FromAgentID, recordID)
			var conflict *lease.ConflictError
			if errors.As(err, &conflict) {
				return nil, &ConflictError{Msg: fmt.Sprintf("副作用冲突：%q 当前由代理 %s 负责；两个代理不能同时负责同一副作用，拒绝交接", key, conflict.Owner)}
			}
			return nil, &ValidationError{Msg: err.Error()}
		}
		transferred = append(transferred, model.SideEffectLease{
			Key: key, OwnerAgentID: toID, FencingToken: l.FencingToken,
			Status: "transferred", AcquiredAt: l.AcquiredAt,
		})
	}

	ctx := req.Context
	if ctx.TaskID == "" {
		ctx.TaskID = req.Task.ID
	}
	if ctx.TaskType == "" {
		ctx.TaskType = req.Task.Type
	}

	record := &model.SwitchRecord{
		ID:                recordID,
		Status:            "completed",
		Task:              req.Task,
		FromAgentID:       from.ID,
		ToAgentID:         to.ID,
		Reason:            reason,
		Context:           ctx,
		UnfinishedActions: actions,
		SideEffects:       transferred,
		Routing:           decision,
		CreatedAt:         now,
		CompletedAt:       now,
	}
	record.Receipt = &model.Receipt{
		ReceiptID: receiptID, RecordID: recordID, Algorithm: "sha256",
		Checksum: record.ContentChecksum(), IssuedAt: now, Actor: "router-layer",
	}

	if err := s.store.Append(record); err != nil {
		s.rollbackLeases(transferred, req.FromAgentID, recordID)
		return nil, fmt.Errorf("持久化切换记录失败: %w", err)
	}
	return &Result{Record: record, Decision: decision}, nil
}

func (s *Service) rollbackLeases(done []model.SideEffectLease, fromID, recordID string) {
	for _, l := range done {
		if _, err := s.leases.Transfer(l.Key, l.OwnerAgentID, fromID, "rollback:"+recordID, s.ttl); err != nil {
			// 回滚失败只记录语义上的不一致；租约管理器的互斥仍保证不会出现双主。
			_ = err
		}
	}
}

func validateRequest(req Request) error {
	if req.Task.ID == "" {
		return &ValidationError{Msg: "task.id 不能为空"}
	}
	if req.Task.Type == "" {
		return &ValidationError{Msg: "task.type 不能为空"}
	}
	if req.FromAgentID == "" {
		return &ValidationError{Msg: "from_agent_id 不能为空"}
	}
	if len(req.UnfinishedActions) == 0 {
		return &ValidationError{Msg: "unfinished_actions 至少包含一个未完成动作"}
	}
	return nil
}

func normalizeActions(in []model.UnfinishedAction, taskID, ownerID, transferID string, now time.Time) []model.UnfinishedAction {
	out := make([]model.UnfinishedAction, 0, len(in))
	for i, a := range in {
		if a.ID == "" {
			a.ID = fmt.Sprintf("ACT-%d-%s", i+1, randSuffix(4))
		}
		if a.Title == "" {
			a.Title = a.ID
		}
		if a.Status == "" {
			a.Status = "pending"
		}
		if a.Progress < 0 {
			a.Progress = 0
		}
		if a.Progress > 1 {
			a.Progress = 1
		}
		a.TaskID = taskID
		a.OwnerAgentID = ownerID
		a.TransferID = transferID
		if a.CreatedAt.IsZero() {
			a.CreatedAt = now
		}
		a.UpdatedAt = now
		out = append(out, a)
	}
	return out
}

func uniqueSideEffectKeys(actions []model.UnfinishedAction) []string {
	seen := map[string]bool{}
	var keys []string
	for _, a := range actions {
		k := a.SideEffectKey
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		keys = append(keys, k)
	}
	return keys
}

func candidateEligible(d *model.RoutingDecision, agentID string) bool {
	for _, c := range d.Candidates {
		if c.AgentID == agentID {
			return c.Eligible
		}
	}
	return false
}

func candidateReason(d *model.RoutingDecision, agentID string) string {
	for _, c := range d.Candidates {
		if c.AgentID == agentID {
			if c.IneligibleReason != "" {
				return c.IneligibleReason
			}
			return "未进入候选"
		}
	}
	return "未知执行者"
}

func newID(prefix string, now time.Time) string {
	return fmt.Sprintf("%s-%s-%s", prefix, now.Format("20060102-150405"), randSuffix(4))
}

func randSuffix(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%0*x", n*2, time.Now().UnixNano()%int64(1<<(n*8)))
	}
	return hex.EncodeToString(b)
}
