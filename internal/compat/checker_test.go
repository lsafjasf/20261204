package compat

import "testing"

func TestRunAgainstLocalMock(t *testing.T) {
	r, err := Run("../..")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	s := r.Summary
	if s.ActorsTotal != 10 || s.Prompts != 3 || s.Callers != 4 || s.Parsers != 3 {
		t.Fatalf("unexpected actor counts: %+v", s)
	}
	if s.NativeCompatible != 1 {
		t.Errorf("expected 1 native-compatible caller, got %d", s.NativeCompatible)
	}
	if s.MapViaAdapter != 7 {
		t.Errorf("expected 7 adapter-compatible actors, got %d", s.MapViaAdapter)
	}
	if s.MustUpgrade != 2 {
		t.Errorf("expected 2 must-upgrade actors, got %d", s.MustUpgrade)
	}
	if s.FailureFields < 10 {
		t.Errorf("expected >=10 distinct failure field paths, got %d", s.FailureFields)
	}

	byID := map[string]ActorResult{}
	for _, a := range r.Actors {
		byID[a.ID] = a
	}
	en := byID["prm-triage-en"]
	if en.Decision != DecisionMapAdapter || !en.Adaptable {
		t.Fatalf("prm-triage-en should map via adapter: %+v", en)
	}
	legacy := byID["prm-triage-legacy"]
	if legacy.Decision != DecisionMustUpgrade || legacy.Adaptable {
		t.Fatalf("legacy prompt must require upgrade: %+v", legacy)
	}
	if legacy.SelfV1 == nil || legacy.SelfV1.SchemaValid {
		t.Fatal("legacy prompt sample should also drift against its declared v1 contract")
	}
	mobile := byID["caller-mobile-ios"]
	if mobile.Decision != DecisionMustUpgrade {
		t.Fatalf("minimal mobile caller lacks locale/owner, expected must_upgrade, got %s", mobile.Decision)
	}
	native := byID["caller-analytics-v2"]
	if native.Decision != DecisionNative || !native.Compatible {
		t.Fatalf("analytics v2 caller should be native compatible: %+v", native)
	}

	// The flat findings feed the page's failure-fields table.
	foundUnknownPriority := false
	for _, f := range r.Findings {
		if f.ActorID == "prm-triage-en" && f.FieldPath == "priority" && f.Code == "unknown_field" && f.Stage == "legacy_vs_v2" {
			foundUnknownPriority = true
		}
	}
	if !foundUnknownPriority {
		t.Error("expected prm-triage-en priority unknown_field finding")
	}

	// Versions manifest carries the old prompt/caller/parser versions.
	v := r.Versions
	if len(v.Prompts) != 3 || len(v.Callers) != 4 || len(v.Parsers) != 3 {
		t.Fatalf("versions counts wrong: %+v", v.Counts)
	}
	if v.Prompts[0].Version == "" || v.Callers[0].Version == "" || v.Parsers[0].Version == "" {
		t.Error("version entries must include versions")
	}
	if v.Contract.OldCoord != "support-triage@1.0.0" || v.Contract.NewCoord != "support-triage@2.0.0" {
		t.Fatalf("contract coords wrong: %+v", v.Contract)
	}

	if r.Diff == nil || len(r.Diff.EnumChanges) == 0 || len(r.Diff.RequiredChanges) == 0 {
		t.Fatal("report must include schema diff sections")
	}
}
