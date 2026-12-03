package catalog

import "testing"

func sampleIndexes() []Index {
	return []Index{
		{ID: "a", Topic: "billing", Version: "2.1", Status: StatusOnline, RunID: "r2"},
		{ID: "b", Topic: "billing", Version: "1.4", Status: StatusOnline, RunID: "r1"},
		{ID: "c", Topic: "billing", Version: "0.9", Status: StatusOffline, RunID: "r0"},
		{ID: "d", Topic: "network", Version: "3.0", Status: StatusOnline, RunID: "r3"},
	}
}

func TestSelectKeepsDualIndexConflict(t *testing.T) {
	sel := Select(sampleIndexes(), "billing", "")
	if !sel.Conflicted {
		t.Fatal("expected dual-index conflict")
	}
	if sel.Primary.ID != "a" || sel.Primary.Version != "2.1" {
		t.Fatalf("unexpected primary: %+v", sel.Primary)
	}
	if sel.Rival == nil || sel.Rival.ID != "b" {
		t.Fatalf("expected rival b, got %+v", sel.Rival)
	}
	if len(sel.ExcludedIDs) != 1 || sel.ExcludedIDs[0] != "c" {
		t.Fatalf("offline index must be excluded, got %v", sel.ExcludedIDs)
	}
}

func TestSelectExplicitVersionSkipsConflict(t *testing.T) {
	sel := Select(sampleIndexes(), "billing", "1.4")
	if sel.Conflicted || sel.Primary.ID != "b" {
		t.Fatalf("explicit version should resolve to b: %+v", sel)
	}
}

func TestSelectOfflineOnlyTopic(t *testing.T) {
	indexes := []Index{{ID: "x", Topic: "archived", Version: "1", Status: StatusOffline}}
	sel := Select(indexes, "archived", "")
	if sel.Primary.ID != "" || len(sel.ExcludedIDs) != 1 {
		t.Fatalf("expected no primary and exclusion, got %+v", sel)
	}
}

func TestCompareVersions(t *testing.T) {
	if compareVersions("2.10", "2.9") <= 0 {
		t.Fatal("2.10 must be greater than 2.9")
	}
	if compareVersions("3", "3.0") != 0 {
		t.Fatal("3 and 3.0 should compare equal")
	}
}
