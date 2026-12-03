package billing_test

import (
	"errors"
	"testing"

	"hedge/internal/billing"
	"hedge/internal/schema"
)

func TestDuplicateChargeIsBlockedAndAudited(t *testing.T) {
	ledger := billing.NewLedger(map[string]billing.Price{
		"primary": {PerThousandPrompt: 2, PerThousandCompletion: 8},
		"backup":  {PerThousandPrompt: 1.5, PerThousandCompletion: 6},
	})
	ledger.StartRecord("req-1", 50_000_000)

	usage := schema.Usage{PromptTokens: 100, CompletionTokens: 50, TotalTokens: 150}
	ledger.AddBranch("req-1", "primary", "primary", usage, false, "")
	ledger.AddBranch("req-1", "backup", "backup", usage, true, "canceled after peer won")
	ledger.MarkWinner("req-1", "primary", "primary")

	winnerCost := ledger.Price("primary").Cost(usage)
	if err := ledger.Charge("req-1", "primary", winnerCost); err != nil {
		t.Fatalf("first charge must succeed: %v", err)
	}
	loserCost := ledger.Price("backup").Cost(usage)
	err := ledger.Charge("req-1", "backup", loserCost)
	if !errors.Is(err, billing.ErrAlreadyBilled) {
		t.Fatalf("expected ErrAlreadyBilled, got %v", err)
	}

	record := ledger.Snapshot()[0]
	if record.BillableCost != winnerCost {
		t.Fatalf("billable cost = %v, want %v", record.BillableCost, winnerCost)
	}
	if len(record.DuplicateCharges) != 1 || !record.DuplicateCharges[0].Blocked {
		t.Fatalf("duplicate charge must be audited as blocked: %+v", record.DuplicateCharges)
	}
	billedBranches := 0
	for _, branch := range record.Branches {
		if branch.Billed {
			billedBranches++
		}
	}
	if billedBranches != 1 {
		t.Fatalf("exactly one branch may be billed, got %d", billedBranches)
	}
}

func TestCostReflectsActualUsage(t *testing.T) {
	price := billing.Price{PerThousandPrompt: 2, PerThousandCompletion: 10}
	cost := price.Cost(schema.Usage{PromptTokens: 1000, CompletionTokens: 200, TotalTokens: 1200})
	want := 2.0 + 2.0
	if cost != want {
		t.Fatalf("cost = %v, want %v", cost, want)
	}
}
