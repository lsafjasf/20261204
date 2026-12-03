package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"agentcancel/internal/agent"
	"agentcancel/internal/store"
)

func TestIrreversibleCallWaitsAndReconciles(t *testing.T) {
	dir := t.TempDir()
	eng := New(dir)
	tool := newBlockingTool("pay", true)
	reconcileEntered := make(chan string, 1)
	eng.onInFlightReconcile = func(callID string) { reconcileEntered <- callID }

	task := &agent.Task{ID: "t-irr", Steps: []agent.Step{
		{Name: "pay-step", Tool: tool, Input: map[string]int{"amount": 100}},
		simpleStep("after", new(atomic.Bool), 0),
	}}

	runDone := make(chan struct{})
	go func() {
		_, _ = eng.Run(context.Background(), task)
		close(runDone)
	}()

	tool.WaitStarted()
	eng.Cancel("用户撤回")
	<-reconcileEntered
	tool.Release()

	select {
	case <-runDone:
	case <-time.After(3 * time.Second):
		t.Fatal("取消后应等待不可逆调用完成而不是挂起")
	}

	if tool.Executions() != 1 {
		t.Fatalf("不可逆调用应真实执行 1 次, 实际 %d", tool.Executions())
	}
	if tool.CanceledInputs() != 0 {
		t.Fatal("不可逆调用收到的 ctx 不应被取消")
	}

	calls, err := eng.IrreversibleCalls()
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0].Status != store.CallSucceeded {
		t.Fatalf("调用记录应为 succeeded, 实际 %+v", calls)
	}

	recs, err := eng.ReconciliationRecords()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0].State != store.ReconcilePending {
		t.Fatalf("应有 1 条 pending 对账, 实际 %+v", recs)
	}
	if recs[0].Outcome != "succeeded" {
		t.Fatalf("对账结果应记录 succeeded, 实际 %q", recs[0].Outcome)
	}

	snap := eng.Snapshot()
	if len(snap.PendingReconciliation) != 1 {
		t.Fatalf("状态页应暴露 1 条待对账, 实际 %v", snap.PendingReconciliation)
	}
	if len(snap.Cancel.InFlightIrreversible) != 1 {
		t.Fatalf("取消结果应记录在途不可逆调用, 实际 %v", snap.Cancel.InFlightIrreversible)
	}

	if err := eng.Reconcile(recs[0].ID, "人工确认已退款"); err != nil {
		t.Fatal(err)
	}
	if ids := eng.PendingReconciliations(); len(ids) != 0 {
		t.Fatalf("对账完成后不应再有待对账, 实际 %v", ids)
	}
}

func TestParallelToolsReceiveCancel(t *testing.T) {
	eng := newTestEngine(t)
	a := newBlockingTool("a", false)
	b := newBlockingTool("b", false)

	task := &agent.Task{ID: "t-par", Steps: []agent.Step{{
		Name:     "parallel-step",
		Parallel: []agent.ToolCall{{Tool: a}, {Tool: b}},
	}}}

	runDone := make(chan struct{})
	go func() {
		_, _ = eng.Run(context.Background(), task)
		close(runDone)
	}()

	a.WaitStarted()
	b.WaitStarted()
	eng.Cancel("停")

	select {
	case <-runDone:
	case <-time.After(3 * time.Second):
		t.Fatal("并行工具取消后应收敛")
	}
	if a.CanceledInputs() == 0 || b.CanceledInputs() == 0 {
		t.Fatal("两个并行工具都应收到取消的 ctx")
	}
}

func TestEventSubscriptionClosesOnCancel(t *testing.T) {
	eng := newTestEngine(t)
	sub := eng.Subscribe()

	events := make(chan string, 8)
	go func() {
		for ev := range sub.Events() {
			events <- ev.Name
		}
		close(events)
	}()

	eng.Cancel("退订场景")
	select {
	case _, ok := <-events:
		if ok {
			t.Fatal("订阅通道应在取消后关闭")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("订阅未随取消关闭")
	}

	if sub.Context().Err() == nil {
		t.Fatal("订阅上下文应已取消")
	}
}

func TestResumeFromLastCheckpoint(t *testing.T) {
	dir := t.TempDir()
	eng := New(dir)

	var step2Ran, step3Ran atomic.Bool
	task := &agent.Task{ID: "t-resume", Steps: []agent.Step{
		simpleStep("s1", new(atomic.Bool), time.Millisecond),
		simpleStep("s2", &step2Ran, time.Millisecond),
		simpleStep("s3", &step3Ran, time.Millisecond),
	}}

	cp, err := eng.Run(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if cp.State != agent.StateCompleted {
		t.Fatalf("首次运行应完成, 实际 %s", cp.State)
	}

	if _, err := eng.Resume(context.Background(), task); err != agent.ErrNothingToResume {
		t.Fatalf("已完成任务恢复应返回 ErrNothingToResume, 实际 %v", err)
	}

	var firstDone atomic.Bool
	blocking := newBlockingTool("blocking", false)
	canceledTask := &agent.Task{ID: "t-resume-2", Steps: []agent.Step{
		simpleStep("c1", &firstDone, time.Millisecond),
		{Name: "c2", Tool: blocking},
		simpleStep("c3", new(atomic.Bool), 0),
	}}
	runDone := make(chan struct{})
	go func() {
		_, _ = eng.Run(context.Background(), canceledTask)
		close(runDone)
	}()
	blocking.WaitStarted()
	eng.Cancel("中断")
	<-runDone
	ccp, err := eng.cpStore.Load()
	if err != nil || ccp.State != agent.StateCanceled {
		t.Fatalf("应处于取消态, err=%v state=%s", err, ccp.State)
	}
	if ccp.LastCompletedIndex < 0 {
		t.Fatal("至少第一个步骤应已落检查点")
	}

	resumeDone := make(chan struct{})
	var resumed *agent.Checkpoint
	var resumeErr error
	go func() {
		resumed, resumeErr = eng.Resume(context.Background(), canceledTask)
		close(resumeDone)
	}()
	blocking.WaitStarted()
	blocking.Release()
	<-resumeDone
	err = resumeErr
	if err != nil {
		t.Fatalf("恢复失败: %v", err)
	}
	if resumed.State != agent.StateCompleted {
		t.Fatalf("恢复后应完成, 实际 %s", resumed.State)
	}
	if resumed.LastCompletedIndex != len(canceledTask.Steps)-1 {
		t.Fatalf("应执行到最后一步, 实际索引 %d", resumed.LastCompletedIndex)
	}

	loaded, err := eng.cpStore.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.CancelHistory) == 0 {
		t.Fatal("取消结果应随检查点可恢复读取")
	}
}

func TestStatusPageReturnsJSON(t *testing.T) {
	eng := newTestEngine(t)
	task := &agent.Task{ID: "t-status", Steps: []agent.Step{
		simpleStep("s1", new(atomic.Bool), time.Millisecond),
	}}
	if _, err := eng.Run(context.Background(), task); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(eng.StatusHandler())
	defer srv.Close()

	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("状态码应为 200, 实际 %d", resp.StatusCode)
	}
	var snap StatusSnapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
		t.Fatal(err)
	}
	if snap.TaskID != "t-status" || snap.State != agent.StateCompleted {
		t.Fatalf("状态页内容不符: %+v", snap)
	}
}

func TestRecordsPersistedAsJSONFiles(t *testing.T) {
	dir := t.TempDir()
	eng := New(dir)
	tool := newBlockingTool("ship", true)
	reconcileEntered := make(chan string, 1)
	eng.onInFlightReconcile = func(callID string) { reconcileEntered <- callID }

	task := &agent.Task{ID: "t-files", Steps: []agent.Step{
		{Name: "ship-step", Tool: tool, Input: "pkg-1"},
	}}
	done := make(chan struct{})
	go func() {
		_, _ = eng.Run(context.Background(), task)
		close(done)
	}()
	tool.WaitStarted()
	eng.Cancel("停发")
	<-reconcileEntered
	tool.Release()
	<-done

	callPath := filepath.Join(dir, "irreversible_calls.json")
	reconPath := filepath.Join(dir, "reconciliations.json")
	cpPath := filepath.Join(dir, "checkpoint.json")
	for _, p := range []string{callPath, reconPath, cpPath} {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("文件未生成: %s (%v)", p, err)
		}
		if !strings.Contains(string(data), "{") {
			t.Fatalf("文件内容不像 JSON: %s", p)
		}
		if !json.Valid(data) {
			t.Fatalf("非法 JSON: %s", p)
		}
	}

	var cp agent.Checkpoint
	data, _ := os.ReadFile(cpPath)
	if err := json.Unmarshal(data, &cp); err != nil {
		t.Fatal(err)
	}
	if cp.State != agent.StateCanceled {
		t.Fatalf("检查点应为 canceled, 实际 %s", cp.State)
	}
}
