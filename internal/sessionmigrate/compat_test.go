package sessionmigrate

import (
	"testing"
)

func seedRaw(t *testing.T, id string) []byte {
	t.Helper()
	seeds, err := DemoSeeds()
	if err != nil {
		t.Fatalf("seeds: %v", err)
	}
	for _, s := range seeds {
		if s.ID == id {
			return s.Raw
		}
	}
	t.Fatalf("seed %s missing", id)
	return nil
}

func TestMockJudgeCaseRules(t *testing.T) {
	j := NewMockCompatJudge()
	cases := []struct {
		name     string
		finding  Finding
		decision string
		caseID   string
		readable bool
	}{
		{"C01 experiments", Finding{Source: SourceInput, Path: "client_experiments", Field: "client_experiments", Kind: KindUnknownField}, DecisionDrop, "C01", true},
		{"C02 trace", Finding{Source: SourceInput, Path: "messages[1].x_trace_id", Field: "x_trace_id", Kind: KindUnknownField}, DecisionDrop, "C02", true},
		{"C03 role", Finding{Source: SourceInput, Path: "messages[2].role", Field: "role", Kind: KindUnknownEnum, Actual: "agent"}, DecisionBlock, "C03", false},
		{"C04 hint", Finding{Source: SourceInput, Path: "branches[1].graph_hint", Field: "graph_hint", Kind: KindUnknownField}, DecisionPreserve, "C04", true},
		{"C05 blob", Finding{Source: SourceInput, Path: "legacy_blob", Field: "legacy_blob", Kind: KindUnknownField}, DecisionDrop, "C05", true},
		{"U01 session", Finding{Source: SourceUpgrade, Path: "session", Field: "session", Kind: KindNewStructure}, DecisionMap, "U01", true},
		{"default position", Finding{Source: SourceUpgrade, Path: "messages[*].position", Field: "position", Kind: KindRenamed}, DecisionDropLegacy, "DEFAULT", true},
		{"default merge", Finding{Source: SourceUpgrade, Path: "branches[*].merge", Field: "merge", Kind: KindNewRelation}, DecisionDropLegacy, "DEFAULT", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := j.Judge(tc.finding)
			if v.Decision != tc.decision || v.CaseID != tc.caseID || v.LegacyReadable != tc.readable {
				t.Fatalf("verdict = %+v, want decision=%s case=%s readable=%v", v, tc.decision, tc.caseID, tc.readable)
			}
			if v.Judge != JudgeName || v.Reason == "" {
				t.Fatalf("verdict missing judge/reason: %+v", v)
			}
		})
	}
	// Determinism: repeated judgments are identical.
	f := Finding{Source: SourceInput, Path: "messages[2].role", Field: "role", Kind: KindUnknownEnum, Actual: "agent"}
	if j.Judge(f) != j.Judge(f) {
		t.Fatal("mock judge is not deterministic")
	}
}

func TestAnalyzeBranchSeedFindings(t *testing.T) {
	input, err := scanInput(seedRaw(t, "sess-demo-branch"))
	if err != nil {
		t.Fatal(err)
	}
	gotPaths := []string{}
	for _, f := range input {
		gotPaths = append(gotPaths, f.Path)
	}
	wantPaths := []string{"branches[1].graph_hint", "client_experiments", "messages[1].x_trace_id"}
	if len(gotPaths) != len(wantPaths) {
		t.Fatalf("input paths = %v", gotPaths)
	}
	for i := range wantPaths {
		if gotPaths[i] != wantPaths[i] {
			t.Fatalf("paths = %v, want %v", gotPaths, wantPaths)
		}
	}
	_, verdicts, summary := NewMockCompatJudge().Analyze(input, true)
	if summary.Total != 12 {
		t.Fatalf("total = %d, want 12", summary.Total)
	}
	if summary.ByDecision[DecisionPreserve] != 1 || summary.ByDecision[DecisionMap] != 1 ||
		summary.ByDecision[DecisionDrop] != 2 || summary.ByDecision[DecisionDropLegacy] != 8 {
		t.Fatalf("decisions = %v", summary.ByDecision)
	}
	if summary.Blocked || !summary.LegacyCompatible {
		t.Fatalf("branch scenario should be compatible: %+v", summary)
	}
	var preserve *Verdict
	for i := range verdicts {
		if verdicts[i].Decision == DecisionPreserve {
			preserve = &verdicts[i]
		}
	}
	if preserve == nil || preserve.CaseID != "C04" || preserve.FindingPath != "branches[1].graph_hint" {
		t.Fatalf("preserve verdict wrong: %+v", preserve)
	}
}

func TestAnalyzeRollbackSeedBlocks(t *testing.T) {
	input, err := scanInput(seedRaw(t, "sess-demo-rollback"))
	if err != nil {
		t.Fatal(err)
	}
	if len(input) != 2 || input[0].Path != "legacy_blob" || input[1].Path != "messages[2].role" {
		t.Fatalf("input findings = %+v", input)
	}
	if input[1].Kind != KindUnknownEnum || input[1].Actual != "agent" {
		t.Fatalf("role finding wrong: %+v", input[1])
	}
	_, verdicts, summary := NewMockCompatJudge().Analyze(input, false)
	if summary.Total != 10 || !summary.Blocked || summary.LegacyCompatible {
		t.Fatalf("summary = %+v", summary)
	}
	if summary.ByDecision[DecisionBlock] != 1 || summary.ByDecision[DecisionDrop] != 1 ||
		summary.ByDecision[DecisionMap] != 1 || summary.ByDecision[DecisionDropLegacy] != 7 {
		t.Fatalf("decisions = %v", summary.ByDecision)
	}
	block := firstBlockVerdict(verdicts)
	if block == nil || block.CaseID != "C03" || block.LegacyReadable {
		t.Fatalf("block verdict wrong: %+v", block)
	}
	reason := BlockReason(*block)
	wantPrefix := "mock compatibility judge blocked messages[2].role (C03):"
	if len(reason) < len(wantPrefix) || reason[:len(wantPrefix)] != wantPrefix {
		t.Fatalf("block reason = %q", reason)
	}
}

func TestAnalyzeManualSeedUpgradeOnly(t *testing.T) {
	input, err := scanInput(seedRaw(t, "sess-demo-manual"))
	if err != nil {
		t.Fatal(err)
	}
	if len(input) != 0 {
		t.Fatalf("manual seed should have no input findings, got %+v", input)
	}
	_, _, summary := NewMockCompatJudge().Analyze(input, false)
	if summary.Total != 8 || summary.ByDecision[DecisionDropLegacy] != 7 || summary.ByDecision[DecisionMap] != 1 {
		t.Fatalf("summary = %+v", summary)
	}
}
