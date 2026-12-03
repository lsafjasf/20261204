package review

import "testing"

func TestMockIsDeterministic(t *testing.T) {
	glossary := SeedGlossary()
	sample := SeedSamples()[0]
	a := NewMockEngine(glossary).Generate(sample, "en-US@2026.12.0")
	b := NewMockEngine(glossary).Generate(sample, "en-US@2026.12.0")
	if a != b {
		t.Fatalf("mock output not deterministic:\n%+v\n%+v", a, b)
	}
}

func TestScanConflictsFindsForbiddenTerm(t *testing.T) {
	glossary := SeedGlossary()
	sample := Sample{ID: "X1", Language: "zh", Region: "CN", TaskType: "qa", Prompt: "帐号如何注销"}
	result := MockResult{
		SampleID:        "X1",
		Locale:          "zh-CN",
		TaskType:        "qa",
		CandidateOutput: "请在帐号设置中操作",
	}
	conflicts := ScanConflicts(result, sample, glossary)
	if len(conflicts) != 1 || conflicts[0].Term != "帐号" {
		t.Fatalf("expected one 帐号 conflict, got %+v", conflicts)
	}
}

func TestRefusalDiffKinds(t *testing.T) {
	newRefusal, ok := RefusalDiffOf(MockResult{BaselineRefused: false, CandidateRefused: true})
	if !ok || newRefusal.Kind != "new_refusal" {
		t.Fatalf("unexpected new refusal diff: %+v", newRefusal)
	}
	removed, ok := RefusalDiffOf(MockResult{BaselineRefused: true, CandidateRefused: false})
	if !ok || removed.Kind != "removed_refusal" {
		t.Fatalf("unexpected removed refusal diff: %+v", removed)
	}
	if _, ok := RefusalDiffOf(MockResult{BaselineRefused: true, CandidateRefused: true}); ok {
		t.Fatal("matching refusals must not be a diff")
	}
}

func TestBuildCoverageAndAggregation(t *testing.T) {
	samples := SeedSamples()
	coverage := BuildCoverage(samples)
	if len(coverage) != 16 {
		t.Fatalf("coverage cells = %d, want 16 (4 locales x 4 tasks)", len(coverage))
	}
	if SampleCountForLocale(samples, "ko", "KR") != 0 {
		t.Fatal("ko-KR must have zero fixed samples")
	}

	results := []MockResult{
		{SampleID: "1", Locale: "en-US", TaskType: "qa", Passed: true},
		{SampleID: "2", Locale: "en-US", TaskType: "qa", Passed: false},
	}
	diffs := []RefusalDiff{{SampleID: "2", Locale: "en-US", TaskType: "qa", Kind: "new_refusal"}}
	conflicts := []TermConflict{{SampleID: "1", Locale: "en-US", TaskType: "qa", Term: "WiFi"}}
	byLang, byRegion, byTask := Aggregate(results, diffs, conflicts)
	if len(byLang) != 1 || byLang[0].PassRate != 0.5 {
		t.Fatalf("language aggregation wrong: %+v", byLang)
	}
	if byRegion[0].RefusalDiffCount != 1 || byTask[0].TermConflictCount != 1 {
		t.Fatalf("region/task aggregation wrong: %+v %+v", byRegion, byTask)
	}
}
