package engine

import (
	"context"
	"testing"
	"time"
)

func runAsync(eng *Engine, plan Plan) chan Summary {
	done := make(chan Summary, 1)
	go func() {
		sum, err := eng.Run(context.Background(), plan)
		if err != nil {
			panic(err)
		}
		done <- sum
	}()
	return done
}

func TestUserCancelPropagatesToAllSubtasks(t *testing.T) {
	exec := newScriptExec()
	exec.latency["slow1"] = 5 * time.Second
	exec.latency["slow2"] = 5 * time.Second
	eng, store := newEngine(t, exec, 4)
	plan := Plan{Tasks: []TaskSpec{
		{ID: "s1", Tool: "slow1"},
		{ID: "s2", Tool: "slow2"},
		{ID: "dep", Tool: "slow1", Deps: []string{"s1"}},
	}}
	done := runAsync(eng, plan)
	time.Sleep(150 * time.Millisecond)
	eng.CancelAll()
	select {
	case sum := <-done:
		if sum.Status != StatusCanceled {
			t.Fatalf("status = %s, want canceled", sum.Status)
		}
		if len(sum.Canceled) != 3 {
			t.Fatalf("canceled = %v, want all 3 subtasks", sum.Canceled)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("run did not finish after user cancel")
	}
	st, err := store.LoadTask("s1")
	if err != nil || st.Status != StatusCanceled {
		t.Fatalf("persisted s1: %+v err=%v", st, err)
	}
}

func TestIndependentSubtaskCancel(t *testing.T) {
	exec := newScriptExec()
	exec.latency["slow"] = 5 * time.Second
	exec.latency["fast"] = 50 * time.Millisecond
	eng, store := newEngine(t, exec, 4)
	plan := Plan{Tasks: []TaskSpec{
		{ID: "victim", Tool: "slow"},
		{ID: "survivor", Tool: "fast"},
		{ID: "child", Tool: "fast", Deps: []string{"victim"}},
	}}
	done := runAsync(eng, plan)
	time.Sleep(100 * time.Millisecond)
	if !eng.CancelTask("victim") {
		t.Fatal("CancelTask returned false for running task")
	}
	select {
	case sum := <-done:
		if len(sum.Canceled) != 1 || sum.Canceled[0] != "victim" {
			t.Fatalf("canceled = %v", sum.Canceled)
		}
		if sum.Results["survivor"] == nil {
			t.Fatal("sibling subtask did not survive independent cancel")
		}
		if len(sum.Skipped) != 1 || sum.Skipped[0] != "child" {
			t.Fatalf("skipped = %v, want child", sum.Skipped)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("run did not finish after independent cancel")
	}
	st, err := store.LoadTask("victim")
	if err != nil || st.Status != StatusCanceled {
		t.Fatalf("persisted victim: %+v err=%v", st, err)
	}
}
