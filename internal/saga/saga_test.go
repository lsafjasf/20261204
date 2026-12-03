package saga

import (
	"path/filepath"
	"strings"
	"testing"
)

func newScenarioRuntime(t *testing.T) (*MockRuntime, []Step) {
	t.Helper()
	rt := NewMockRuntime()
	steps, err := BuildOrderScenario(rt, "ORD-TEST-1")
	if err != nil {
		t.Fatalf("build scenario: %v", err)
	}
	return rt, steps
}

func TestExecutorStopsAtFailureAndKeepsChain(t *testing.T) {
	rt, steps := newScenarioRuntime(t)
	exec := (&Executor{Runtime: rt}).Run(steps)

	if exec.FailedAt != "step-6" {
		t.Fatalf("expected failure at step-6, got %q", exec.FailedAt)
	}
	if len(exec.FailureChain) != 1 {
		t.Fatalf("expected 1 failure link, got %d", len(exec.FailureChain))
	}
	link := exec.FailureChain[0]
	if link.IdempotencyKey != steps[5].IdempotencyKey {
		t.Fatal("failure chain must retain the original idempotency key")
	}
	if !strings.Contains(link.Error, "carrier gateway") {
		t.Fatalf("unexpected error: %s", link.Error)
	}

	completed := exec.CompletedSteps()
	if len(completed) != 5 {
		t.Fatalf("expected 5 completed steps, got %d", len(completed))
	}
	for _, r := range exec.Results {
		if r.Step.ID == "step-6" && r.Status != StatusFailed {
			t.Fatal("step-6 must be failed")
		}
	}
}

func TestPlannerClassifiesAndIssuesNewKeys(t *testing.T) {
	rt, steps := newScenarioRuntime(t)
	exec := (&Executor{Runtime: rt}).Run(steps)

	plan, err := (&Planner{Policy: NewMockPolicy()}).Build("test plan", exec)
	if err != nil {
		t.Fatalf("build plan: %v", err)
	}

	// Completed steps: 1,2,3,4,5 -> reversible 1,2,4; irreversible 3,5.
	if len(plan.Compensations) != 3 {
		t.Fatalf("expected 3 compensations, got %d", len(plan.Compensations))
	}
	if len(plan.ManualItems) != 2 {
		t.Fatalf("expected 2 manual items, got %d", len(plan.ManualItems))
	}

	// LIFO order: step-4, step-2, step-1.
	wantOrder := []string{"step-4", "step-2", "step-1"}
	for i, want := range wantOrder {
		if plan.Compensations[i].StepID != want {
			t.Fatalf("compensation %d = %s, want %s (LIFO)", i, plan.Compensations[i].StepID, want)
		}
	}

	seen := map[string]bool{}
	for _, c := range plan.Compensations {
		if c.CompensationKey == c.OriginalIdempotencyKey {
			t.Fatalf("compensation for %s reused the original key", c.StepID)
		}
		if !strings.HasPrefix(c.CompensationKey, "comp_") {
			t.Fatalf("new key has wrong prefix: %s", c.CompensationKey)
		}
		if seen[c.CompensationKey] {
			t.Fatalf("duplicate compensation key: %s", c.CompensationKey)
		}
		seen[c.CompensationKey] = true
	}

	manualTools := map[string]bool{}
	for _, m := range plan.ManualItems {
		manualTools[m.Tool] = true
		if m.Status != "open" || m.Advice == "" {
			t.Fatalf("manual item %s must be open with advice", m.StepID)
		}
	}
	if !manualTools["send_email"] || !manualTools["dispatch_shipper"] {
		t.Fatalf("wrong irreversible tools: %v", manualTools)
	}
}

func TestRunnerIsIdempotentOnReplay(t *testing.T) {
	rt, steps := newScenarioRuntime(t)
	exec := (&Executor{Runtime: rt}).Run(steps)
	plan, err := (&Planner{Policy: NewMockPolicy()}).Build("replay plan", exec)
	if err != nil {
		t.Fatalf("build plan: %v", err)
	}

	runner := &Runner{Runtime: rt}
	if err := runner.Apply(plan); err != nil {
		t.Fatalf("first apply: %v", err)
	}
	realEffects := func() int {
		n := 0
		for _, e := range rt.Effects() {
			if !e.Duplicate {
				n++
			}
		}
		return n
	}
	effectsAfterFirst := realEffects()

	// Re-apply must not create fresh side effects.
	if err := runner.Apply(plan); err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if realEffects() != effectsAfterFirst {
		t.Fatalf("replay created real side effects: before=%d after=%d",
			effectsAfterFirst, realEffects())
	}
	for _, c := range plan.Compensations {
		if c.Status != "compensated" {
			t.Fatalf("completed compensation must stay compensated on replay, got %s (%s)", c.Status, c.StepID)
		}
	}

	// The original forward keys must never appear on compensation calls.
	original := map[string]bool{}
	for _, s := range steps {
		original[s.IdempotencyKey] = true
	}
	for _, c := range plan.Compensations {
		if original[c.CompensationKey] {
			t.Fatal("compensation key collided with an original forward key")
		}
	}
}

func TestStorePersistsAndUpdatesManualItem(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(filepath.Join(dir, "plans"))
	if err != nil {
		t.Fatal(err)
	}

	rt, steps := newScenarioRuntime(t)
	exec := (&Executor{Runtime: rt}).Run(steps)
	plan, err := (&Planner{Policy: NewMockPolicy()}).Build("persist plan", exec)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(plan); err != nil {
		t.Fatal(err)
	}

	loaded, err := store.Get(plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.FailureChain) != 1 || loaded.FailureChain[0].IdempotencyKey != steps[5].IdempotencyKey {
		t.Fatal("persisted plan lost the original failure chain")
	}

	updated, err := store.UpdateManualItem(plan.ID, "step-3", "resolved", "工单 #42 已联系客户")
	if err != nil {
		t.Fatal(err)
	}
	updatedItem := findManual(t, updated, "step-3")
	if updatedItem.Status != "resolved" {
		t.Fatalf("status = %s", updatedItem.Status)
	}

	reloaded, err := store.Get(plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	m := findManual(t, reloaded, "step-3")
	if m.Status != "resolved" || m.ResolvedNote == "" || m.UpdatedAt == nil {
		t.Fatalf("manual update not persisted: %+v", m)
	}

	plans, err := store.List()
	if err != nil || len(plans) != 1 {
		t.Fatalf("list = %v, %v", plans, err)
	}
}

func findManual(t *testing.T, plan *Plan, stepID string) ManualItem {
	t.Helper()
	for _, m := range plan.ManualItems {
		if m.StepID == stepID {
			return m
		}
	}
	t.Fatalf("manual item %s not found", stepID)
	return ManualItem{}
}

func TestMockPolicyRejectsUnknownReversibleTool(t *testing.T) {
	policy := NewMockPolicy()
	kind, advice := policy.Classify(Step{ID: "x", Tool: "mystery_tool"})
	if kind != Irreversible || advice == "" {
		t.Fatalf("tool without compensator must be irreversible with advice, got %s %q", kind, advice)
	}
	kind, _ = policy.Classify(Step{ID: "y", Tool: "charge_payment", CompensateTool: "refund_payment"})
	if kind != Reversible {
		t.Fatalf("expected reversible, got %s", kind)
	}
}

func TestNewIdempotencyKeyIsUnique(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		key, err := NewIdempotencyKey("k")
		if err != nil {
			t.Fatal(err)
		}
		if seen[key] {
			t.Fatalf("duplicate key: %s", key)
		}
		seen[key] = true
	}
}
