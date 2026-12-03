package strategy

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"escsearch/internal/retrieval"
)

// Store 抽象会话持久化，引擎每产生一个决策就落盘一次。
type Store interface {
	Save(session Session) error
}

// Engine 驱动置信度逐级升级的检索链路。
type Engine struct {
	mu         sync.Mutex
	index      *retrieval.Index
	levels     []LevelConfig
	gate       float64
	store      Store
	clarifier  *Clarifier
	pauseChans map[string]chan struct{}
	stepDelay  time.Duration
}

// NewEngine 创建引擎，levels 为空时使用默认四级链路。
func NewEngine(store Store, levels []LevelConfig, gate float64) *Engine {
	if len(levels) == 0 {
		levels = DefaultLevels
	}
	if gate <= 0 {
		gate = DefaultConfidenceGate
	}
	return &Engine{
		index:      retrieval.NewIndex(retrieval.Corpus),
		levels:     levels,
		gate:       gate,
		store:      store,
		clarifier:  NewClarifier(),
		pauseChans: map[string]chan struct{}{},
	}
}

// ErrSessionPaused 表示会话在升级间隙被暂停。
var ErrSessionPaused = errors.New("升级链路已暂停，等待恢复")

// Pause 暂停指定会话，已在执行中的当前级别会跑完，下一级别前挂起。
func (e *Engine) Pause(sessionID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.pauseChans[sessionID]; ok {
		return
	}
	ch := make(chan struct{})
	e.pauseChans[sessionID] = ch
}

// Resume 恢复被暂停的会话。
func (e *Engine) Resume(sessionID string) {
	e.mu.Lock()
	ch, ok := e.pauseChans[sessionID]
	if ok {
		delete(e.pauseChans, sessionID)
	}
	e.mu.Unlock()
	if ok {
		close(ch)
	}
}

// IsPaused 返回会话是否处于暂停状态。
func (e *Engine) IsPaused(sessionID string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, ok := e.pauseChans[sessionID]
	return ok
}

// SetStepDelay 设置每级执行前的模拟延迟，便于观察暂停行为（测试可设 0）。
func (e *Engine) SetStepDelay(d time.Duration) {
	e.mu.Lock()
	e.stepDelay = d
	e.mu.Unlock()
}

func (e *Engine) waitIfPaused(ctx context.Context, sessionID string) error {
	e.mu.Lock()
	ch, ok := e.pauseChans[sessionID]
	e.mu.Unlock()
	if !ok {
		return nil
	}
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Run 执行完整升级链路，直到置信度达标、预算耗尽或链路走完。
func (e *Engine) Run(ctx context.Context, session *Session) error {
	for levelIdx, cfg := range e.levels {
		if err := e.waitIfPaused(ctx, session.ID); err != nil {
			return err
		}
		if err := e.sleepCancellable(ctx); err != nil {
			return err
		}

		session.MutexLock()
		session.CurrentLevel = int(cfg.Level)
		budgetBefore := session.BudgetLeft
		budgetLeft := session.BudgetLeft
		session.MutexUnlock()
		if budgetLeft < cfg.Cost {
			// 预算不足以支付下一级：硬停并向用户发起 mock 澄清。
			session.MutexLock()
			session.Status = StatusBudgetCap
			session.Clarification = ptrClarification(e.clarifier.Ask(session.Query, e.allEvidence(session)))
			decision := Decision{
				Level:          int(cfg.Level),
				LevelName:      cfg.Name,
				Action:         "blocked_budget",
				Confidence:     session.Confidence,
				ConfidenceGate: e.gate,
				Cost:           cfg.Cost,
				BudgetBefore:   budgetBefore,
				BudgetAfter:    budgetLeft,
				Reason: fmt.Sprintf(
					"剩余预算 %d 不足以支付「%s」所需成本 %d，停止升级并询问用户",
					budgetLeft, cfg.Name, cfg.Cost),
				NewEvidence: []Evidence{},
				At:          time.Now(),
			}
			session.Decisions = append(session.Decisions, decision)
			session.UpdatedAt = time.Now()
			session.MutexUnlock()
			return e.persist(session)
		}

		session.MutexLock()
		decision := e.executeLevel(ctx, session, cfg)
		session.BudgetUsed += cfg.Cost
		session.BudgetLeft = session.BudgetTotal - session.BudgetUsed
		decision.BudgetBefore = budgetBefore
		decision.BudgetAfter = session.BudgetLeft
		session.Confidence = decision.Confidence
		session.Decisions = append(session.Decisions, decision)
		session.UpdatedAt = time.Now()
		session.MutexUnlock()
		if err := e.persist(session); err != nil {
			return err
		}

		if decision.Confidence >= e.gate {
			session.MutexLock()
			session.Status = StatusSucceeded
			session.UpdatedAt = time.Now()
			session.MutexUnlock()
			return e.persist(session)
		}

		// 已是最高级别仍不达标：预算规则同样要求停下来询问用户。
		if levelIdx == len(e.levels)-1 {
			session.MutexLock()
			session.Status = StatusBudgetCap
			session.Clarification = ptrClarification(e.clarifier.Ask(session.Query, e.allEvidence(session)))
			session.UpdatedAt = time.Now()
			session.MutexUnlock()
			return e.persist(session)
		}
	}
	return nil
}

func (e *Engine) sleepCancellable(ctx context.Context) error {
	e.mu.Lock()
	delay := e.stepDelay
	e.mu.Unlock()
	if delay <= 0 {
		return nil
	}
	select {
	case <-time.After(delay):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (e *Engine) persist(session *Session) error {
	if e.store == nil {
		return nil
	}
	return e.store.Save(session.Snapshot())
}

func (e *Engine) allEvidence(session *Session) []Evidence {
	var out []Evidence
	for _, decision := range session.Decisions {
		out = append(out, decision.NewEvidence...)
	}
	return out
}

func ptrClarification(c Clarification) *Clarification { return &c }
