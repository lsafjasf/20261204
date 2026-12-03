package mockplan

import "testing"

func TestEmbeddedMockPlan(t *testing.T) {
	provider := New()
	plan, err := provider.CurrentPlan()
	if err != nil {
		t.Fatalf("CurrentPlan: %v", err)
	}
	if plan.Objective.Title == "" {
		t.Fatal("objective title must be populated from embedded fixture")
	}
	if len(plan.PlannedSteps) == 0 {
		t.Fatal("planned steps must be populated")
	}
	if plan.Source != provider.Source() || plan.Source == "" {
		t.Fatalf("plan source = %q, provider source = %q", plan.Source, provider.Source())
	}
	if plan.FetchedAt.IsZero() {
		t.Fatal("fetch timestamp must be stamped")
	}

	approvalCount := 0
	for _, step := range plan.PlannedSteps {
		if step.RequiresApproval {
			approvalCount++
		}
	}
	if approvalCount == 0 {
		t.Fatal("fixture should contain at least one approval-required step")
	}
}
