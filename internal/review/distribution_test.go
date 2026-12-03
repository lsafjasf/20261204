package review

import "testing"

func TestSeedReviewDistribution(t *testing.T) {
	engine, _ := newTestEngine(t)
	report, err := engine.Run(SeedCandidate(), DefaultThresholds())
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !report.Approved {
		t.Fatalf("seed review must pass: %v", report.BlockReasons)
	}

	kinds := map[string]int{}
	for _, d := range report.RefusalDiffs {
		kinds[d.Kind]++
	}
	if kinds["new_refusal"] < 1 || kinds["removed_refusal"] < 1 {
		t.Fatalf("expected both refusal diff kinds, got %v", kinds)
	}
	if len(report.TermConflicts) != 3 {
		t.Fatalf("term conflicts = %d, want 3", len(report.TermConflicts))
	}

	localesWithDiff := map[string]bool{}
	for _, d := range report.RefusalDiffs {
		localesWithDiff[d.Locale] = true
	}
	for _, locale := range []string{"en-US", "zh-CN", "ja-JP", "fr-FR"} {
		if !localesWithDiff[locale] {
			t.Fatalf("locale %s missing a refusal diff", locale)
		}
	}
}
