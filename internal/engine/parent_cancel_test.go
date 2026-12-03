package engine

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"agentcancel/internal/agent"
)

func TestParentContextCancelPropagates(t *testing.T) {
	eng := newTestEngine(t)
	parent, cancelParent := context.WithCancel(context.Background())
	started := make(chan struct{})
	var once sync.Once

	task := &agent.Task{ID: "t-parent", Steps: []agent.Step{{
		Name: "blocking",
		Run: func(ctx context.Context) error {
			once.Do(func() { close(started) })
			<-ctx.Done()
			return ctx.Err()
		},
	}, simpleStep("later", new(atomic.Bool), 0)}}

	runDone := make(chan struct{})
	var runErr error
	go func() {
		_, runErr = eng.Run(parent, task)
		close(runDone)
	}()

	<-started
	cancelParent()
	<-runDone

	if runErr == nil {
		t.Fatal("父上下文取消应使 Run 返回错误")
	}
	if !errors.Is(context.Cause(parent), context.Canceled) && runErr == nil {
		t.Fatalf("意外状态: %v", runErr)
	}
	snap := eng.Snapshot()
	if snap.State != agent.StateCanceled {
		t.Fatalf("父上下文取消后任务应为 canceled, 实际 %s", snap.State)
	}
	if len(snap.Cancel.QueuedSkipped) != 1 || snap.Cancel.QueuedSkipped[0] != "later" {
		t.Fatalf("排队步骤应被跳过, 实际 %v", snap.Cancel.QueuedSkipped)
	}
}

func TestCancelCausePreserved(t *testing.T) {
	eng := newTestEngine(t)
	task := &agent.Task{ID: "t-cause", Steps: []agent.Step{
		simpleStep("s1", new(atomic.Bool), 0),
	}}

	eng.Cancel("明确原因")
	cp, err := eng.Run(context.Background(), task)
	if err == nil {
		t.Fatal("预取消应返回错误")
	}
	if !errors.Is(err, agent.ErrTaskCanceled) {
		t.Fatalf("应能 errors.Is 到 ErrTaskCanceled, 实际 %v", err)
	}
	if cp.Cancel == nil || cp.Cancel.Cause == "" {
		t.Fatal("取消结果应保留原因")
	}
}
