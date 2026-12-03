package review

import "testing"

func TestCoveredLanguageFailureRejectsReview(t *testing.T) {
	engine, _ := newTestEngine(t)
	report, err := engine.Run(SeedCandidate(), Thresholds{
		MinPassRate:       1.01,
		MaxRefusalDiffPct: 0.30,
		MaxTermConflicts:  3,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if report.Approved {
		t.Fatal("review must be rejected when a covered language misses the pass-rate gate")
	}
	found := false
	for _, reason := range report.BlockReasons {
		if reason == "lang:en: pass rate below threshold" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected language-level block reason, got %v", report.BlockReasons)
	}
}

func TestReviewRecordsRefusalDiffsAndConflicts(t *testing.T) {
	engine, _ := newTestEngine(t)
	report, err := engine.Run(SeedCandidate(), DefaultThresholds())
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(report.Results) != len(SeedSamples()) {
		t.Fatalf("results = %d, want %d", len(report.Results), len(SeedSamples()))
	}
	for _, d := range report.RefusalDiffs {
		if d.Kind != "new_refusal" && d.Kind != "removed_refusal" {
			t.Fatalf("invalid refusal diff kind: %s", d.Kind)
		}
		if d.BaselineRefused == d.CandidateRefused {
			t.Fatalf("refusal diff with equal refusal flags: %+v", d)
		}
	}
	if len(report.TermConflicts) == 0 {
		t.Fatal("deterministic seed should produce term conflicts")
	}
	for _, c := range report.TermConflicts {
		if c.Term == "" || c.Reason == "" {
			t.Fatalf("incomplete term conflict: %+v", c)
		}
	}
}
