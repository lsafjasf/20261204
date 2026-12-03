package engine

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// fakeTool 是测试工具：可配置为可逆或不可逆，并观测传入的 ctx 是否被取消。
// manualBlock 为 true 时，每次 Execute 都会阻塞，直到 Release 或 ctx 取消，
// 同一个工具可在恢复场景下被重复执行。
type fakeTool struct {
	name         string
	irreversible bool
	delay        time.Duration
	failErr      error
	manualBlock  bool

	mu            sync.Mutex
	currentDone   chan struct{}
	startedCh     chan struct{}
	executions    atomic.Int32
	ctxCanceled   atomic.Int32
	ctxUncanceled atomic.Int32
}

func newFakeTool(name string, irreversible bool) *fakeTool {
	return &fakeTool{
		name:         name,
		irreversible: irreversible,
		startedCh:    make(chan struct{}, 16),
	}
}

func newBlockingTool(name string, irreversible bool) *fakeTool {
	t := newFakeTool(name, irreversible)
	t.manualBlock = true
	return t
}

// WaitStarted 阻塞直到下一次 Execute 进入，可重复等待。
func (t *fakeTool) WaitStarted() {
	<-t.startedCh
}

// Release 放行当前正在执行的调用；没有在途调用时为空操作。
func (t *fakeTool) Release() {
	t.mu.Lock()
	done := t.currentDone
	t.currentDone = nil
	t.mu.Unlock()
	if done != nil {
		close(done)
	}
}

func (t *fakeTool) Name() string          { return t.name }
func (t *fakeTool) Irreversible() bool    { return t.irreversible }
func (t *fakeTool) Executions() int       { return int(t.executions.Load()) }
func (t *fakeTool) CanceledInputs() int   { return int(t.ctxCanceled.Load()) }
func (t *fakeTool) UncanceledInputs() int { return int(t.ctxUncanceled.Load()) }

func (t *fakeTool) Execute(ctx context.Context, input any) (any, error) {
	t.executions.Add(1)
	if ctx.Err() != nil {
		t.ctxCanceled.Add(1)
	} else {
		t.ctxUncanceled.Add(1)
	}

	t.startedCh <- struct{}{}

	if t.manualBlock {
		done := make(chan struct{})
		t.mu.Lock()
		t.currentDone = done
		t.mu.Unlock()

		select {
		case <-done:
		case <-ctx.Done():
			t.ctxCanceled.Add(1)
			t.Release()
			return nil, ctx.Err()
		}
	} else if t.delay > 0 {
		select {
		case <-time.After(t.delay):
		case <-ctx.Done():
			t.ctxCanceled.Add(1)
			return nil, ctx.Err()
		}
	}

	if t.failErr != nil {
		return nil, t.failErr
	}
	return "ok:" + t.name, nil
}
