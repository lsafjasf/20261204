package review

import "testing"

func TestRunReviewBlocksLanguageWithoutSamples(t *testing.T) {
	engine, _ := newTestEngine(t)
	candidate := SeedCandidate()

	report, err := engine.Run(candidate, DefaultThresholds())
	if err != nil {
		t.Fatalf("run: %v", err)
	}

	var ko *LanguageStatus
	for i := range report.LanguageStatus {
		if report.LanguageStatus[i].Locale == "ko-KR" {
			ko = &report.LanguageStatus[i]
		}
	}
	if ko == nil {
		t.Fatal("ko-KR missing from language status")
	}
	if ko.Eligible {
		t.Fatal("ko-KR must not be eligible without fixed samples")
	}
	if ko.SampleCount != 0 {
		t.Fatalf("ko-KR sample count = %d, want 0", ko.SampleCount)
	}
}

func TestApprovedReviewManifestExcludesBlockedLanguage(t *testing.T) {
	engine, _ := newTestEngine(t)
	candidate := SeedCandidate()
	report, err := engine.Run(candidate, StrictThresholds())
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !report.Approved {
		t.Fatalf("expected approved review, reasons: %v", report.BlockReasons)
	}

	manifest, err := engine.BuildManifest(report.ID)
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	if len(manifest.Configs) != 4 {
		t.Fatalf("manifest configs = %d, want 4", len(manifest.Configs))
	}
	for _, cfg := range manifest.Configs {
		if cfg.Locale() == "ko-KR" {
			t.Fatal("language without samples must never be enabled in manifest")
		}
	}
	if manifest.Checksum == "" {
		t.Fatal("manifest checksum missing")
	}

	loaded, err := engine.Store.LoadManifest(manifest.ManifestID)
	if err != nil || loaded.Checksum != manifest.Checksum {
		t.Fatal("manifest not persisted correctly")
	}
}

func TestRejectedReviewCannotBuildManifest(t *testing.T) {
	engine, _ := newTestEngine(t)
	report, err := engine.Run(SeedCandidate(), Thresholds{
		MinPassRate:       1.01,
		MaxRefusalDiffPct: 0,
		MaxTermConflicts:  0,
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if report.Approved {
		t.Fatal("review should be rejected by impossible thresholds")
	}
	if _, err := engine.BuildManifest(report.ID); err == nil {
		t.Fatal("manifest build must fail for unapproved review")
	}
}

func TestRollbackOnlyAffectsTargetLanguage(t *testing.T) {
	engine, _ := newTestEngine(t)
	first, err := engine.BuildManifest(mustReview(t, engine).ID)
	if err != nil {
		t.Fatalf("first manifest: %v", err)
	}

	// Second manifest with a bumped zh-CN prompt version.
	candidate := SeedCandidate()
	candidate.Version = "prompt-2026.12.1"
	for i := range candidate.Configs {
		if candidate.Configs[i].Locale() == "zh-CN" {
			candidate.Configs[i].PromptVer = "zh-CN@2026.12.1"
		}
	}
	report, err := engine.Run(candidate, StrictThresholds())
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	second, err := engine.BuildManifest(report.ID)
	if err != nil {
		t.Fatalf("second manifest: %v", err)
	}

	next, err := engine.RollbackLanguage(second.ManifestID, "zh-CN")
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	zh, ok := findConfig(next.Configs, "zh-CN")
	if !ok || zh.PromptVer != "zh-CN@2026.12.0" {
		t.Fatalf("zh-CN not rolled back: %+v", zh)
	}
	en, _ := findConfig(next.Configs, "en-US")
	originalEN, _ := findConfig(first.Configs, "en-US")
	if en.PromptVer != originalEN.PromptVer {
		t.Fatal("rollback must not change other languages")
	}
	if next.Predecessor != second.ManifestID {
		t.Fatal("rollback manifest must point at the rolled-back manifest")
	}
}

func mustReview(t *testing.T, engine *Engine) ReviewReport {
	t.Helper()
	report, err := engine.Run(SeedCandidate(), StrictThresholds())
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !report.Approved {
		t.Fatalf("review not approved: %v", report.BlockReasons)
	}
	return report
}
