package engine

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"agentcancel/internal/agent"
	"agentcancel/internal/event"
	"agentcancel/internal/store"
)

// Engine 负责任务执行、取消传播、检查点与对账。
type Engine struct {
	cpStore   store.CheckpointStore
	callStore *store.CallStore
	recStore  *store.ReconciliationStore
	now       func() time.Time

	mu               sync.Mutex
	task             *agent.Task
	cp               *agent.Checkpoint
	stepStates       []agent.StepState
	pendingRecon     []string
	inFlight         []string
	canceledInFlight []string

	bus             *event.Bus
	cancelOnce      sync.Once
	cancelFunc      context.CancelCauseFunc
	runCtx          context.Context
	cancelRequested bool
	cancelCause     error

	idCounter atomic.Uint64

	// onInFlightReconcile 在取消命中在途不可逆调用、对账记录创建后触发，仅用于同步观测。
	onInFlightReconcile func(callID string)
}

// New 在 dataDir 下创建引擎，JSON 文件与本地检查点都落在该目录。
func New(dataDir string) *Engine {
	ctx, cancel := context.WithCancelCause(context.Background())
	return &Engine{
		cpStore:    store.NewLocalMockCheckpoint(dataDir),
		callStore:  store.NewCallStore(filepath.Join(dataDir, "irreversible_calls.json")),
		recStore:   store.NewReconciliationStore(filepath.Join(dataDir, "reconciliations.json")),
		now:        time.Now,
		bus:        event.NewBus(),
		runCtx:     ctx,
		cancelFunc: cancel,
	}
}

// Bus 暴露事件总线，订阅者上下文派生自任务上下文。
func (e *Engine) Bus() *event.Bus {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.bus
}

// Subscribe 基于任务运行上下文建立事件订阅，
// 取消信号会同时关闭订阅上下文与事件通道。
func (e *Engine) Subscribe() *event.Subscription {
	e.mu.Lock()
	bus := e.bus
	ctx := e.runCtx
	e.mu.Unlock()
	return bus.Subscribe(ctx)
}

func (e *Engine) newID(prefix string) string {
	return fmt.Sprintf("%s-%d-%d", prefix, e.now().UnixNano(), e.idCounter.Add(1))
}

// beginRun 为一次运行准备全新的取消机制与事件总线。
// 取消上下文在此刻就创建，保证 Cancel 在 Run/Resume 之前到达也不会丢失。
func (e *Engine) beginRun() {
	e.resetRun(false)
}

// resetRun 重建运行上下文。clearCancel 为 true 时清除历史取消标记，
// 用于从检查点恢复；为 false 时保留预取消，用于正常 Run。
func (e *Engine) resetRun(clearCancel bool) {
	ctx, cancel := context.WithCancelCause(context.Background())
	e.mu.Lock()
	previousRequested := e.cancelRequested
	previousCause := e.cancelCause
	e.cancelOnce = sync.Once{}
	e.cancelFunc = cancel
	e.runCtx = ctx
	e.cancelRequested = false
	e.cancelCause = nil
	e.canceledInFlight = nil
	e.bus = event.NewBus()
	e.mu.Unlock()

	// 若 Cancel 已在 Run/Resume 之前到达，立即把停止信号接入新上下文。
	if previousRequested && !clearCancel {
		cancel(previousCause)
	}
}

// runContext 把引擎级取消上下文与外部 parent 串联：
// 任意一方取消，停止信号都传播进任务，cause 保留。
func (e *Engine) runContext(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	stop := context.AfterFunc(e.runCtx, func() {
		cancel(context.Cause(e.runCtx))
	})
	// AfterFunc 不会对已经取消的上下文补触发，这里处理预取消场景。
	if cause := context.Cause(e.runCtx); cause != nil {
		cancel(cause)
	}
	return ctx, func() {
		stop()
		cancel(nil)
	}
}

// Run 从头执行任务。parent 被取消时停止信号同样传播进任务。
func (e *Engine) Run(parent context.Context, task *agent.Task) (*agent.Checkpoint, error) {
	e.beginRun()

	e.mu.Lock()
	e.task = task
	e.stepStates = make([]agent.StepState, len(task.Steps))
	for i := range e.stepStates {
		e.stepStates[i] = agent.StepPending
	}
	e.pendingRecon = nil
	e.inFlight = nil
	e.cp = &agent.Checkpoint{
		TaskID:             task.ID,
		LastCompletedIndex: -1,
		State:              agent.StateQueued,
		Completed:          []agent.StepResult{},
		UpdatedAt:          e.now(),
	}
	e.mu.Unlock()

	if err := e.persistLocked(); err != nil {
		return nil, err
	}

	ctx, stop := e.runContext(parent)
	defer stop()

	return e.execute(ctx, task, 0)
}

// Resume 从本地 mock 的最后检查点恢复，只从 LastCompletedIndex 之后继续。
func (e *Engine) Resume(parent context.Context, task *agent.Task) (*agent.Checkpoint, error) {
	cp, err := e.cpStore.Load()
	if err != nil {
		return nil, err
	}
	if cp.State == agent.StateCompleted {
		return cp, agent.ErrNothingToResume
	}
	if cp.TaskID != task.ID {
		return nil, fmt.Errorf("检查点任务 %s 与待恢复任务 %s 不匹配", cp.TaskID, task.ID)
	}
	if cp.LastCompletedIndex >= len(task.Steps)-1 {
		return cp, agent.ErrNothingToResume
	}

	e.resetRun(true)

	e.mu.Lock()
	e.task = task
	e.stepStates = make([]agent.StepState, len(task.Steps))
	for i := range e.stepStates {
		e.stepStates[i] = agent.StepPending
	}
	for _, r := range cp.Completed {
		if r.Index >= 0 && r.Index < len(e.stepStates) {
			e.stepStates[r.Index] = r.State
		}
	}
	e.pendingRecon = append(e.pendingRecon, cp.ReconciliationIDs()...)
	e.inFlight = nil
	e.cp = cp
	start := cp.LastCompletedIndex + 1
	e.mu.Unlock()

	ctx, stop := e.runContext(parent)
	defer stop()
	return e.execute(ctx, task, start)
}

// Cancel 主动取消任务，重复调用保持幂等。
func (e *Engine) Cancel(reason string) {
	cause := agent.ErrTaskCanceled
	if reason != "" {
		cause = fmt.Errorf("%w: %s", agent.ErrTaskCanceled, reason)
	}

	e.mu.Lock()
	if e.cancelRequested {
		e.mu.Unlock()
		return
	}
	e.cancelRequested = true
	e.cancelCause = cause
	cf := e.cancelFunc
	bus := e.bus
	e.mu.Unlock()

	e.cancelOnce.Do(func() {
		if cf != nil {
			cf(cause)
		}
		bus.Close()
	})
}
