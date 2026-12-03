package engine

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// scriptExec is a deterministic Executor for tests.
type scriptExec struct {
	mu          sync.Mutex
	calls       map[string]int
	latency     map[string]time.Duration
	fail        map[string]error
	inflight    int
	maxInflight int
}

func newScriptExec() *scriptExec {
	return &scriptExec{
		calls:   map[string]int{},
		latency: map[string]time.Duration{},
		fail:    map[string]error{},
	}
}

func (s *scriptExec) Call(ctx context.Context, tool string, args map[string]any) (any, error) {
	s.mu.Lock()
	s.calls[tool]++
	s.inflight++
	if s.inflight > s.maxInflight {
		s.maxInflight = s.inflight
	}
	lat := s.latency[tool]
	err := s.fail[tool]
	s.mu.Unlock()

	timer := time.NewTimer(lat)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		s.mu.Lock()
		s.inflight--
		s.mu.Unlock()
		return nil, ctx.Err()
	case <-timer.C:
	}
	s.mu.Lock()
	s.inflight--
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return map[string]any{"tool": tool}, nil
}

func (s *scriptExec) ExecCount() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]int{}
	for k, v := range s.calls {
		out[k] = v
	}
	return out
}

func newEngine(t *testing.T, exec Executor, concurrency int) (*Engine, *StateStore) {
	t.Helper()
	store, err := NewStateStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return New(exec, store, concurrency), store
}

func TestDependencyGatingAndMerge(t *testing.T) {
	exec := newScriptExec()
	eng, _ := newEngine(t, exec, 4)
	plan := Plan{Tasks: []TaskSpec{
		{ID: "a", Tool: "ta"},
		{ID: "b", Tool: "tb", Deps: []string{"a"}},
	}}
	sum, err := eng.Run(context.Background(), plan)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Status != StatusSucceeded {
		t.Fatalf("status = %s, want succeeded", sum.Status)
	}
	if len(sum.Results) != 2 || sum.Results["a"] == nil || sum.Results["b"] == nil {
		t.Fatalf("merged results incomplete: %v", sum.Results)
	}
	b, _ := eng.Task("b")
	a, _ := eng.Task("a")
	if b.StartedAt.Before(*a.FinishedAt) {
		t.Fatal("dependent started before its dependency succeeded")
	}
}

func TestPartialFailurePersisted(t *testing.T) {
	exec := newScriptExec()
	exec.fail["bad"] = errors.New("boom")
	eng, store := newEngine(t, exec, 4)
	plan := Plan{Tasks: []TaskSpec{
		{ID: "ok", Tool: "good"},
		{ID: "bad", Tool: "bad"},
		{ID: "down", Tool: "good", Deps: []string{"bad"}},
	}}
	sum, err := eng.Run(context.Background(), plan)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Status != StatusFailed {
		t.Fatalf("status = %s, want failed (partial failure)", sum.Status)
	}
	if len(sum.Failed) != 1 || sum.Failed[0] != "bad" {
		t.Fatalf("failed = %v", sum.Failed)
	}
	if len(sum.Skipped) != 1 || sum.Skipped[0] != "down" {
		t.Fatalf("skipped = %v", sum.Skipped)
	}
	if sum.Results["ok"] == nil {
		t.Fatal("sibling result missing from merged summary")
	}
	// Partial failure state must be maintained in the JSON files.
	st, err := store.LoadTask("bad")
	if err != nil || st.Status != StatusFailed || st.Error == "" {
		t.Fatalf("persisted bad task: %+v err=%v", st, err)
	}
	st, err = store.LoadTask("down")
	if err != nil || st.Status != StatusSkipped || st.SkipReason == "" {
		t.Fatalf("persisted skipped task: %+v err=%v", st, err)
	}
}

func TestDuplicateArgsExecuteOnce(t *testing.T) {
	exec := newScriptExec()
	eng, _ := newEngine(t, exec, 4)
	plan := Plan{Tasks: []TaskSpec{
		{ID: "one", Tool: "fetch", Args: map[string]any{"a": 1, "b": 2}},
		{ID: "two", Tool: "fetch", Args: map[string]any{"b": 2, "a": 1}},
	}}
	sum, err := eng.Run(context.Background(), plan)
	if err != nil {
		t.Fatal(err)
	}
	if got := sum.ToolExecNum["fetch"]; got != 1 {
		t.Fatalf("fetch executed %d times, want 1", got)
	}
	two, _ := eng.Task("two")
	if two.DedupedOf != "one" || two.Status != StatusSucceeded {
		t.Fatalf("dedup task state: %+v", two)
	}
	if sum.Deduped["two"] != "one" {
		t.Fatalf("summary dedup map: %v", sum.Deduped)
	}
}

func TestConcurrencyLimit(t *testing.T) {
	exec := newScriptExec()
	for _, tool := range []string{"t0", "t1", "t2", "t3", "t4"} {
		exec.latency[tool] = 50 * time.Millisecond
	}
	eng, _ := newEngine(t, exec, 2)
	plan := Plan{}
	for i, tool := range []string{"t0", "t1", "t2", "t3", "t4"} {
		plan.Tasks = append(plan.Tasks, TaskSpec{ID: string(rune('a' + i)), Tool: tool})
	}
	if _, err := eng.Run(context.Background(), plan); err != nil {
		t.Fatal(err)
	}
	if exec.maxInflight > 2 {
		t.Fatalf("max inflight = %d, want <= 2", exec.maxInflight)
	}
}
