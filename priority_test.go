package main

import (
	"reflect"
	"testing"
)

func TestValidatePriorities(t *testing.T) {
	valid := ValidatePriorities(DefaultPriorities())
	if !valid.Valid {
		t.Fatalf("default priorities should pass: %+v", valid.Checks)
	}
	if len(valid.Order) != 4 {
		t.Fatalf("expected four scopes, got %v", valid.Order)
	}
	want := []string{ScopeSystem, ScopeDeveloper, ScopeUser, ScopeTool}
	if !reflect.DeepEqual(valid.Order, want) {
		t.Fatalf("unexpected precedence order: got %v want %v", valid.Order, want)
	}

	tests := []struct {
		name  string
		table PriorityTable
	}{
		{name: "duplicate rank", table: PriorityTable{
			ScopeSystem: 4, ScopeDeveloper: 3, ScopeUser: 3, ScopeTool: 1,
		}},
		{name: "missing scope", table: PriorityTable{
			ScopeSystem: 4, ScopeDeveloper: 3, ScopeUser: 2,
		}},
		{name: "wrong precedence", table: PriorityTable{
			ScopeSystem: 1, ScopeDeveloper: 2, ScopeUser: 3, ScopeTool: 4,
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := ValidatePriorities(test.table)
			if result.Valid {
				t.Fatalf("invalid priority table unexpectedly passed: %v", result.Order)
			}
			failed := 0
			for _, check := range result.Checks {
				if !check.Passed {
					failed++
				}
			}
			if failed == 0 {
				t.Fatal("expected at least one failed check")
			}
		})
	}
}

func TestDetectConflictsProducesExplainableArbitration(t *testing.T) {
	state := seedState(nowUTC())
	if len(state.CurrentConflicts) != 5 {
		t.Fatalf("expected 5 seeded conflicts, got %d", len(state.CurrentConflicts))
	}

	confirmation := conflictByTopic(t, state.CurrentConflicts, "confirmation")
	if confirmation.Status != ConflictOpen {
		t.Fatalf("confirmation conflict should start open: %s", confirmation.Status)
	}
	if confirmation.WinnerScope != ScopeSystem || confirmation.WinnerRuleID != "sys-high-risk" {
		t.Fatalf("unexpected winner: %s/%s", confirmation.WinnerScope, confirmation.WinnerRuleID)
	}
	if len(confirmation.Reasons) < 4 {
		t.Fatalf("expected explainable reason chain, got %v", confirmation.Reasons)
	}
	if len(confirmation.AffectedSampleIDs) == 0 {
		t.Fatal("conflict should identify affected local mock samples")
	}
	if confirmation.AffectedSampleIDs[0] != "sample-refund-transfer" {
		t.Fatalf("unexpected affected sample: %v", confirmation.AffectedSampleIDs)
	}
}

func conflictByTopic(t *testing.T, conflicts []Conflict, topic string) Conflict {
	t.Helper()
	for _, conflict := range conflicts {
		if conflict.Topic == topic {
			return conflict
		}
	}
	t.Fatalf("conflict topic %q not found", topic)
	return Conflict{}
}
