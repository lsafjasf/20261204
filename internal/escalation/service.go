package escalation

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
)

// MaxMinDuration 限制最短期限上限，避免申请无限期授权。
const MaxMinDuration = 24 * time.Hour

// SubmitInput 是智能体生成提权申请的输入：目标动作、必要范围、最短期限与理由。
type SubmitInput struct {
	TaskID          string
	AgentID         string
	Action          TargetAction
	Scope           Scope
	MinDurationText string
	Reason          string
	Source          string
}

// DecisionInput 是审批人的决定。
type DecisionInput struct {
	Approved  bool
	DecidedBy string
	Note      string
}

// Service 编排提权申请、重复合并、审批下发与任务级回收。
type Service struct {
	mu       sync.Mutex
	clock    Clock
	auth     *MockAuthority
	audit    *AuditStore
	requests map[string]*EscalationRequest
	order    []string
}

// NewService 创建提权服务。audit 可为 nil（仅测试内存场景）。
func NewService(auth *MockAuthority, audit *AuditStore, clock Clock) *Service {
	if clock == nil {
		clock = SystemClock{}
	}
	return &Service{
		clock:    clock,
		auth:     auth,
		audit:    audit,
		requests: map[string]*EscalationRequest{},
	}
}

// Clock 返回服务时钟。
func (s *Service) Clock() Clock { return s.clock }

// Authority 返回本地 mock 权限中心。
func (s *Service) Authority() *MockAuthority { return s.auth }

// Audit 返回 JSON 审计存储。
func (s *Service) Audit() *AuditStore { return s.audit }

// Submit 校验并提交申请。相同任务/目标动作/必要范围的重复申请会合并到
// 已有申请：不新建单，而是追加保留新理由、累加合并次数，并把重复理由写入 JSON。
// 返回的 *EscalationRequest 是活指针，智能体可直接 Wait；HTTP 层请用 Get/List 取克隆。
func (s *Service) Submit(in SubmitInput) (*EscalationRequest, bool, error) {
	if err := ValidateInput(in); err != nil {
		return nil, false, err
	}
	duration, err := time.ParseDuration(strings.TrimSpace(in.MinDurationText))
	if err != nil {
		return nil, false, fmt.Errorf("%w: 最短期限 %q 无法按 Go duration 解析（示例 10m、2h）: %v", ErrInvalidRequest, in.MinDurationText, err)
	}
	if duration <= 0 {
		return nil, false, fmt.Errorf("%w: 最短期限必须为正数", ErrInvalidRequest)
	}
	if duration > MaxMinDuration {
		return nil, false, fmt.Errorf("%w: 最短期限不得超过 %s", ErrInvalidRequest, MaxMinDuration)
	}

	now := s.clock.Now()
	source := strings.TrimSpace(in.Source)
	if source == "" {
		source = "agent.submit"
	}
	key := DedupKey(in.TaskID, in.Action.ID, in.Scope)

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, id := range s.order {
		existing := s.requests[id]
		if existing.DedupKey != key {
			continue
		}
		if existing.Status != StatusPending && existing.Status != StatusApproved {
			continue
		}
		entry := ReasonEntry{Reason: strings.TrimSpace(in.Reason), Source: source, At: now}
		existing.Reasons = append(existing.Reasons, entry)
		existing.MergeCount++
		existing.UpdatedAt = now
		if s.audit != nil {
			rec := DuplicateReasonRecord{
				ID:         NewID("DUP"),
				At:         now,
				RequestID:  existing.ID,
				DedupKey:   key,
				TaskID:     in.TaskID,
				AgentID:    in.AgentID,
				ActionID:   in.Action.ID,
				Scope:      CloneScope(in.Scope),
				MergeCount: existing.MergeCount,
				NewReason:  entry.Reason,
				Source:     source,
			}
			if err := s.audit.AddDuplicateReason(rec); err != nil {
				return existing, true, fmt.Errorf("写入重复理由审计失败: %w", err)
			}
		}
		return existing, true, nil
	}

	req := &EscalationRequest{
		ID:              NewID("REQ"),
		TaskID:          strings.TrimSpace(in.TaskID),
		AgentID:         strings.TrimSpace(in.AgentID),
		Action:          TargetAction{ID: strings.TrimSpace(in.Action.ID), Description: in.Action.Description},
		Scope:           CloneScope(in.Scope),
		MinDuration:     duration,
		MinDurationText: strings.TrimSpace(in.MinDurationText),
		Reasons:         []ReasonEntry{{Reason: strings.TrimSpace(in.Reason), Source: source, At: now}},
		Status:          StatusPending,
		DedupKey:        key,
		CreatedAt:       now,
		UpdatedAt:       now,
		decisionSignal:  make(chan struct{}),
	}
	s.requests[req.ID] = req
	s.order = append(s.order, req.ID)
	return req, false, nil
}

// Approve 批准申请并通过本地 mock 下发任务级授权，随后唤醒等待的智能体。
func (s *Service) Approve(id string, in DecisionInput) (*EscalationRequest, error) {
	s.mu.Lock()
	req, ok := s.requests[id]
	if !ok {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	if req.Status != StatusPending {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: 申请 %s 当前状态为 %s", ErrNotPending, id, req.Status)
	}
	now := s.clock.Now()
	decidedBy := strings.TrimSpace(in.DecidedBy)
	if decidedBy == "" {
		decidedBy = "reviewer"
	}
	req.Status = StatusApproved
	req.Decision = &ReviewDecision{Approved: true, DecidedBy: decidedBy, Note: in.Note, At: now}
	req.UpdatedAt = now
	grant := s.auth.GrantFromRequest(req)
	req.GrantID = grant.ID
	req.signalDecision()
	clone := req.Clone()
	s.mu.Unlock()
	return clone, nil
}

// Reject 拒绝申请并唤醒等待的智能体。
func (s *Service) Reject(id string, in DecisionInput) (*EscalationRequest, error) {
	s.mu.Lock()
	req, ok := s.requests[id]
	if !ok {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	if req.Status != StatusPending {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: 申请 %s 当前状态为 %s", ErrNotPending, id, req.Status)
	}
	now := s.clock.Now()
	decidedBy := strings.TrimSpace(in.DecidedBy)
	if decidedBy == "" {
		decidedBy = "reviewer"
	}
	req.Status = StatusRejected
	req.Decision = &ReviewDecision{Approved: false, DecidedBy: decidedBy, Note: in.Note, At: now}
	req.UpdatedAt = now
	req.signalDecision()
	clone := req.Clone()
	s.mu.Unlock()
	return clone, nil
}

// Get 返回申请的克隆快照。
func (s *Service) Get(id string) (*EscalationRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	req, ok := s.requests[id]
	if !ok {
		return nil, ErrNotFound
	}
	return req.Clone(), nil
}

// List 按创建顺序返回全部申请的克隆快照。
func (s *Service) List() []*EscalationRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*EscalationRequest, 0, len(s.order))
	for _, id := range s.order {
		out = append(out, s.requests[id].Clone())
	}
	return out
}

// EndTask 在任务结束时回收该任务的全部权限，并把回收结果写入 JSON。
// 权限只对当前任务生效，任务结束即自动回收，不依赖审批人手动操作。
func (s *Service) EndTask(taskID, reason string) (*RevocationRecord, error) {
	if strings.TrimSpace(taskID) == "" {
		return nil, fmt.Errorf("%w: task_id 不能为空", ErrInvalidRequest)
	}
	s.mu.Lock()
	now := s.clock.Now()
	grantResults := s.auth.RevokeTask(taskID, reason)
	record := &RevocationRecord{
		ID:      NewID("REV"),
		At:      now,
		TaskID:  taskID,
		Trigger: TriggerTaskEnd,
		Reason:  reason,
		Grants:  grantResults,
	}
	for _, g := range grantResults {
		switch g.Status {
		case GrantStatusRevoked:
			record.RevokedCount++
		case GrantStatusExpired:
			record.ExpiredCount++
		default:
			record.FailedCount++
		}
	}
	record.Result = RevokeResultSuccess
	if record.FailedCount > 0 {
		record.Result = RevokeResultPartial
	}
	if s.audit != nil {
		if err := s.audit.AddRevocation(*record); err != nil {
			s.mu.Unlock()
			return nil, fmt.Errorf("写入回收结果审计失败: %w", err)
		}
	}
	s.mu.Unlock()
	return record, nil
}

// ReapExpired 兜底回收到达最短期限（TTL）的授权，按任务分组写回收记录。
func (s *Service) ReapExpired() ([]*RevocationRecord, error) {
	s.mu.Lock()
	expired := s.auth.ExpireDue()
	if len(expired) == 0 {
		s.mu.Unlock()
		return nil, nil
	}
	byTask := map[string][]GrantRevocation{}
	taskOrder := make([]string, 0)
	for _, g := range expired {
		if _, ok := byTask[g.TaskID]; !ok {
			taskOrder = append(taskOrder, g.TaskID)
		}
		byTask[g.TaskID] = append(byTask[g.TaskID], g)
	}
	records := make([]*RevocationRecord, 0, len(taskOrder))
	for _, taskID := range taskOrder {
		grants := byTask[taskID]
		record := &RevocationRecord{
			ID:      NewID("REV"),
			At:      s.clock.Now(),
			TaskID:  taskID,
			Trigger: TriggerTTLExpiry,
			Reason:  "授权到达申请声明的最短期限，TTL 兜底自动回收",
			Result:  RevokeResultSuccess,
			Grants:  grants,
		}
		record.ExpiredCount = len(grants)
		if s.audit != nil {
			if err := s.audit.AddRevocation(*record); err != nil {
				s.mu.Unlock()
				return records, fmt.Errorf("写入 TTL 回收审计失败: %w", err)
			}
		}
		records = append(records, record)
	}
	s.mu.Unlock()
	return records, nil
}

// StartReaper 按间隔周期性执行 TTL 兜底回收，随 ctx 取消退出。
func (s *Service) StartReaper(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			records, err := s.ReapExpired()
			if err != nil {
				log.Printf("reaper: %v", err)
			}
			for _, rec := range records {
				log.Printf("reaper: task=%s 过期回收 %d 条授权", rec.TaskID, len(rec.Grants))
			}
		}
	}
}

// ValidateInput 校验提权申请三要素与理由。
func ValidateInput(in SubmitInput) error {
	if strings.TrimSpace(in.TaskID) == "" {
		return fmt.Errorf("%w: task_id 不能为空（权限必须绑定当前任务）", ErrInvalidRequest)
	}
	if strings.TrimSpace(in.AgentID) == "" {
		return fmt.Errorf("%w: agent_id 不能为空", ErrInvalidRequest)
	}
	if strings.TrimSpace(in.Action.ID) == "" {
		return fmt.Errorf("%w: 目标动作 action.id 不能为空", ErrInvalidRequest)
	}
	if len(in.Scope.Resources) == 0 {
		return fmt.Errorf("%w: 必要范围 scope.resources 至少包含一个资源", ErrInvalidRequest)
	}
	if len(in.Scope.Operations) == 0 {
		return fmt.Errorf("%w: 必要范围 scope.operations 至少包含一个操作", ErrInvalidRequest)
	}
	for _, resource := range in.Scope.Resources {
		if strings.TrimSpace(resource) == "" {
			return fmt.Errorf("%w: scope.resources 不能包含空资源", ErrInvalidRequest)
		}
	}
	if strings.TrimSpace(in.MinDurationText) == "" {
		return fmt.Errorf("%w: 最短期限 min_duration 不能为空", ErrInvalidRequest)
	}
	if strings.TrimSpace(in.Reason) == "" {
		return fmt.Errorf("%w: 申请理由 reason 不能为空", ErrInvalidRequest)
	}
	return nil
}
