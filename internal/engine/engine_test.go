package engine

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"agentcancel/internal/agent"
)

func newTestEngine(t *testing.T) *Engine {
	t.Helper()
	return New(t.TempDir())
}

func simpleStep(name string, ran *atomic.Bool, delay time.Duration) agent.Step {
	return agent.Step{
		Name: name,
		Run: func(ctx context.Context) error {
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				return ctx.Err()
			}
			ran.Store(true)
			return nil
		},
	}
}

func TestRunCompletesAllSteps(t *testing.T) {
	eng := newTestEngine(t)
	var a, b atomic.Bool
	task := &agent.Task{
		ID: "t1",
		Steps: []agent.Step{
			simpleStep("s1", &a, time.Millisecond),
			simpleStep("s2", &b, time.Millisecond),
		},
	}

	cp, err := eng.Run(context.Background(), task)
	if err != nil {
		t.Fatalf("Run 返回错误: %v", err)
	}
	if cp.State != agent.StateCompleted {
		t.Fatalf("状态应为 completed, 实际 %s", cp.State)
	}
	if cp.LastCompletedIndex != 1 {
		t.Fatalf("最后完成索引应为 1, 实际 %d", cp.LastCompletedIndex)
	}
	if !a.Load() || !b.Load() {
		t.Fatal("所有步骤都应执行")
	}
}

func TestCancelPropagatesToQueuedSteps(t *testing.T) {
	eng := newTestEngine(t)
	release := make(chan struct{})
	started := make(chan struct{})
	var startOnce sync.Once
	var thirdRan atomic.Bool

	task := &agent.Task{
		ID: "t2",
		Steps: []agent.Step{
			{
				Name: "s1",
				Run: func(ctx context.Context) error {
					startOnce.Do(func() { close(started) })
					select {
					case <-release:
						return nil
					case <-ctx.Done():
						return ctx.Err()
					}
				},
			},
			simpleStep("s2", new(atomic.Bool), 0),
			simpleStep("s3", &thirdRan, 0),
		},
	}

	runErr := make(chan error, 1)
	go func() {
		_, err := eng.Run(context.Background(), task)
		runErr <- err
	}()

	<-started
	eng.Cancel("用户请求")
	err := <-runErr
	if !errors.Is(err, agent.ErrTaskCanceled) {
		t.Fatalf("应返回取消错误, 实际 %v", err)
	}

	snap := eng.Snapshot()
	if snap.State != agent.StateCanceled {
		t.Fatalf("状态应为 canceled, 实际 %s", snap.State)
	}
	if snap.LastCompletedIndex != -1 {
		t.Fatalf("没有步骤应完成, 实际最后索引 %d", snap.LastCompletedIndex)
	}
	if thirdRan.Load() {
		t.Fatal("排队中的 s3 不应执行")
	}
	if snap.Cancel == nil || len(snap.Cancel.QueuedSkipped) != 2 {
		t.Fatalf("应记录 2 个排队跳过步骤, 实际 %+v", snap.Cancel)
	}
	if !strings.Contains(snap.Cancel.Cause, "用户请求") {
		t.Fatalf("取消原因应包含用户请求, 实际 %q", snap.Cancel.Cause)
	}
}

func TestRepeatedCancelIsIdempotent(t *testing.T) {
	eng := newTestEngine(t)

	eng.Cancel("第一次")
	eng.Cancel("第二次")
	eng.Cancel("")

	task := &agent.Task{ID: "t3", Steps: []agent.Step{
		simpleStep("s1", new(atomic.Bool), 0),
	}}
	cp, err := eng.Run(context.Background(), task)
	if !errors.Is(err, agent.ErrTaskCanceled) {
		t.Fatalf("预取消应生效, 实际 %v", err)
	}
	if cp.State != agent.StateCanceled {
		t.Fatalf("状态应为 canceled, 实际 %s", cp.State)
	}
	if len(cp.CancelHistory) != 1 {
		t.Fatalf("取消历史应只有 1 条, 实际 %d", len(cp.CancelHistory))
	}
	if !strings.Contains(cp.CancelHistory[0].Cause, "第一次") {
		t.Fatalf("应保留第一次取消原因, 实际 %q", cp.CancelHistory[0].Cause)
	}
}
