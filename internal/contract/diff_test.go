package contract

import "testing"

func loadBundle(t *testing.T) (*Contract, *Contract, *MappingFile) {
	t.Helper()
	v1, err := LoadContract("../../contracts/triage-v1.json")
	if err != nil {
		t.Fatalf("load v1: %v", err)
	}
	v2, err := LoadContract("../../contracts/triage-v2.json")
	if err != nil {
		t.Fatalf("load v2: %v", err)
	}
	mf, err := LoadMapping("../../contracts/migration-mapping.json")
	if err != nil {
		t.Fatalf("load mapping: %v", err)
	}
	return v1, v2, mf
}

func TestDiffDetectsRenamesRequiredAndEnums(t *testing.T) {
	v1, v2, mf := loadBundle(t)
	d := Diff(v1, v2, mf.Entries)

	if d.FromContract != "support-triage@1.0.0" || d.ToContract != "support-triage@2.0.0" {
		t.Fatalf("unexpected coords: %s -> %s", d.FromContract, d.ToContract)
	}

	var sawTicketRename, sawPriorityRename bool
	for _, fd := range d.FieldDiffs {
		if fd.Path == "ticket_id" && fd.Kind == FieldRenamed {
			sawTicketRename = true
		}
		if fd.Path == "priority" && fd.Kind == FieldRenamed {
			sawPriorityRename = true
		}
	}
	if !sawTicketRename || !sawPriorityRename {
		t.Fatalf("expected ticket_id/priority renames in diff: %+v", d.FieldDiffs)
	}

	foundCaseAdded := false
	for _, rc := range d.RequiredChanges {
		if rc.Field == "case_id" && rc.Change == "added_required" && rc.MappedTo == "" {
			foundCaseAdded = true
		}
	}
	if !foundCaseAdded {
		t.Fatalf("case_id should be a new required field: %+v", d.RequiredChanges)
	}

	var severityEnum *EnumChange
	for i := range d.EnumChanges {
		if d.EnumChanges[i].FieldPath == "severity" {
			severityEnum = &d.EnumChanges[i]
		}
	}
	if severityEnum == nil {
		t.Fatal("expected enum change for severity")
	}
	wantRenames := map[string]string{"urgent": "P0", "high": "P1", "medium": "P2", "low": "P3"}
	if len(severityEnum.Renamed) != 4 {
		t.Fatalf("expected 4 enum renames, got %+v", severityEnum.Renamed)
	}
	for _, rn := range severityEnum.Renamed {
		if wantRenames[rn.From] != rn.To {
			t.Fatalf("bad rename %s->%s", rn.From, rn.To)
		}
	}
	if !contains(severityEnum.Added, "blocker") {
		t.Fatalf("expected added blocker enum, got %v", severityEnum.Added)
	}

	var categoryEnum *EnumChange
	for i := range d.EnumChanges {
		if d.EnumChanges[i].FieldPath == "issue_category" {
			categoryEnum = &d.EnumChanges[i]
		}
	}
	if categoryEnum == nil || !contains(categoryEnum.Added, "security") || !contains(categoryEnum.Added, "outage") {
		t.Fatalf("issue_category should add security/outage: %+v", categoryEnum)
	}
	if d.BreakingCount < 5 {
		t.Fatalf("expected several breaking diffs, got %d", d.BreakingCount)
	}
}
func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}
