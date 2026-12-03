package memoryscope

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// 各作用域允许的最大有效期，临时上下文必须快速失效。
const (
	maxPreferenceTTL  = 90 * 24 * time.Hour
	maxTaskFactTTL    = 30 * 24 * time.Hour
	maxTempContextTTL = 30 * time.Minute
)

// 候选未声明 TTL 时使用的默认有效期。
const (
	defaultPreferenceTTL  = 30 * 24 * time.Hour
	defaultTaskFactTTL    = 7 * 24 * time.Hour
	defaultTempContextTTL = 10 * time.Minute
)

// maxTTL 返回作用域允许的有效期上限。
func maxTTL(scope Scope) time.Duration {
	switch scope {
	case ScopePreference:
		return maxPreferenceTTL
	case ScopeTaskFact:
		return maxTaskFactTTL
	case ScopeTempContext:
		return maxTempContextTTL
	default:
		return 0
	}
}

func defaultTTL(scope Scope) time.Duration {
	switch scope {
	case ScopePreference:
		return defaultPreferenceTTL
	case ScopeTaskFact:
		return defaultTaskFactTTL
	case ScopeTempContext:
		return defaultTempContextTTL
	default:
		return 0
	}
}

// Service 编排记忆的写入校验、召回授权、撤销与使用记录追踪。
// 内部用互斥锁串行化写操作，避免多个 goroutine 同时改 JSON 文件。
type Service struct {
	store Store
	clock Clock
	mu    sync.Mutex
}

// Option 配置 Service。
type Option func(*Service)

// WithClock 注入自定义时钟，主要用于测试。
func WithClock(clock Clock) Option {
	return func(s *Service) { s.clock = clock }
}

// NewService 创建记忆服务。
func NewService(store Store, opts ...Option) *Service {
	s := &Service{store: store, clock: SystemClock{}}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// RejectReason 记录候选被拒绝的原因，写入流程必须可解释、可审计。
type RejectReason struct {
	CandidateID string `json:"candidate_id"`
	Reason      string `json:"reason"`
}

// IngestReport 汇总一次候选摄取的结果。
type IngestReport struct {
	Accepted []Memory       `json:"accepted"`
	Rejected []RejectReason `json:"rejected"`
}

// validate 在写入前判断作用域与有效期，任何不满足条件的候选都会被拒绝。
func (s *Service) validate(c Candidate, now time.Time) (Memory, error) {
	if !c.Scope.Valid() {
		return Memory{}, fmt.Errorf("%w: %q", ErrInvalidScope, c.Scope)
	}
	if c.ProjectID == "" || c.Key == "" || c.Value == "" {
		return Memory{}, fmt.Errorf("%w: project_id/key/value 均不能为空", ErrMissingField)
	}
	if c.Erroneous {
		issue := c.Issue
		if issue == "" {
			issue = "候选被标记为错误"
		}
		return Memory{}, fmt.Errorf("%w: %s", ErrErroneousCandidate, issue)
	}

	mem := Memory{
		ID:        c.ID,
		ProjectID: c.ProjectID,
		Scope:     c.Scope,
		Key:       c.Key,
		Value:     c.Value,
		CreatedAt: now,
		Source:    c.Source,
	}
	if mem.ID == "" {
		mem.ID = newID("mem")
	}

	limit := maxTTL(c.Scope)
	if !c.ExpiresAt.IsZero() {
		// mock 直接给定过期时刻：已过期立即拒绝；同时不能突破作用域上限。
		if !now.Before(c.ExpiresAt) {
			return Memory{}, fmt.Errorf("%w: 过期时刻 %s", ErrCandidateExpired, c.ExpiresAt.Format(time.RFC3339))
		}
		if c.ExpiresAt.Sub(now) > limit {
			return Memory{}, fmt.Errorf("%w: %s 超过 %s 上限", ErrTTLExceeded, c.ExpiresAt.Sub(now), c.Scope)
		}
		mem.ExpiresAt = c.ExpiresAt
		return mem, nil
	}

	ttl := time.Duration(c.TTLMillis) * time.Millisecond
	if c.TTLMillis == 0 {
		ttl = defaultTTL(c.Scope)
	}
	if ttl <= 0 {
		return Memory{}, ErrTTLNonPositive
	}
	if ttl > limit {
		return Memory{}, fmt.Errorf("%w: %s 超过作用域 %s 的上限 %s", ErrTTLExceeded, ttl, c.Scope, limit)
	}
	mem.ExpiresAt = now.Add(ttl)
	return mem, nil
}

// WriteMemory 写入单条候选，写入前完成作用域与有效期校验，按 ID upsert。
func (s *Service) WriteMemory(ctx context.Context, c Candidate) (Memory, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.clock.Now()
	mem, err := s.validate(c, now)
	if err != nil {
		return Memory{}, err
	}
	memories, err := s.store.LoadMemories(ctx)
	if err != nil {
		return Memory{}, err
	}
	upserted := false
	for i := range memories {
		if memories[i].ID == mem.ID {
			memories[i] = mem
			upserted = true
			break
		}
	}
	if !upserted {
		memories = append(memories, mem)
	}
	if err := s.store.SaveMemories(ctx, memories); err != nil {
		return Memory{}, err
	}
	return mem, nil
}

// IngestCandidates 从候选源（本地 mock）拉取全部候选并逐条校验入库。
// 过期、错误、作用域或有效期不合法的候选进入 Rejected，不会影响后续回答。
func (s *Service) IngestCandidates(ctx context.Context, source CandidateSource) (IngestReport, error) {
	candidates, err := source.FetchCandidates(ctx)
	if err != nil {
		return IngestReport{}, err
	}

	report := IngestReport{Accepted: []Memory{}, Rejected: []RejectReason{}}
	now := s.clock.Now()

	s.mu.Lock()
	defer s.mu.Unlock()

	memories, err := s.store.LoadMemories(ctx)
	if err != nil {
		return IngestReport{}, err
	}
	for _, c := range candidates {
		mem, verr := s.validate(c, now)
		if verr != nil {
			id := c.ID
			if id == "" {
				id = "(空 ID)"
			}
			report.Rejected = append(report.Rejected, RejectReason{CandidateID: id, Reason: verr.Error()})
			continue
		}
		upserted := false
		for i := range memories {
			if memories[i].ID == mem.ID {
				memories[i] = mem
				upserted = true
				break
			}
		}
		if !upserted {
			memories = append(memories, mem)
		}
		report.Accepted = append(report.Accepted, mem)
	}
	if err := s.store.SaveMemories(ctx, memories); err != nil {
		return IngestReport{}, err
	}
	return report, nil
}
