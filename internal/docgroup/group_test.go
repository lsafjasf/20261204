package docgroup

import "testing"

func sampleDocs() []Document {
	return []Document{
		{DocID: "a1", LineageID: "L1", TranslationGroupID: "T1", ContentHash: "h2", Version: "2.0", Lang: "zh", Title: "指南v2", IndexSource: "kb-cn", Score: 0.9},
		{DocID: "a1-copy", LineageID: "L1", TranslationGroupID: "T1", ContentHash: "h2", Version: "2.0", Lang: "zh", Title: "指南v2", IndexSource: "kb-eu", Score: 0.8},
		{DocID: "a1-en", LineageID: "L1", TranslationGroupID: "T1", ContentHash: "h2-en", Version: "2.0", Lang: "en", Title: "Guide v2", IndexSource: "kb-eu", Score: 0.85},
		{DocID: "a0", LineageID: "L1", TranslationGroupID: "T1", ContentHash: "h1", Version: "1.0", Lang: "zh", Title: "指南v1", IndexSource: "kb-archive", Score: 0.5},
		{DocID: "b1", LineageID: "L2", ContentHash: "hb", Version: "1.0", Lang: "zh", Title: "独立文档", IndexSource: "kb-cn", Score: 0.7},
	}
}

func TestGroupMergesCopiesTranslationsVersions(t *testing.T) {
	groups := NewGrouper().Group(sampleDocs())
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups, got %d", len(groups))
	}
	main := findGroupByLineage(groups, "L1")
	if main == nil {
		t.Fatal("L1 group missing")
	}
	if main.MemberCount != 4 {
		t.Fatalf("expected 4 members, got %d", main.MemberCount)
	}
	if !main.HasVersionDiff {
		t.Error("expected HasVersionDiff=true across 1.0 and 2.0")
	}
	if len(main.Versions) != 2 || main.Versions[0].Version != "2.0" {
		t.Fatalf("versions must stay visible and be newest first: %+v", main.Versions)
	}
	wantSources := map[string]bool{"kb-cn": true, "kb-eu": true, "kb-archive": true}
	for _, source := range main.IndexSources {
		if !wantSources[source] {
			t.Errorf("unexpected index source %q", source)
		}
	}
	if len(main.IndexSources) != 3 {
		t.Fatalf("every index source must remain visible: %v", main.IndexSources)
	}
	roles := map[string]string{}
	for _, member := range main.Members {
		roles[member.DocID] = member.Role
	}
	if roles["a1-copy"] != "copy" {
		t.Errorf("a1-copy role = %q, want copy", roles["a1-copy"])
	}
	if roles["a1-en"] != "translation" {
		t.Errorf("a1-en role = %q, want translation", roles["a1-en"])
	}
	if roles["a0"] != "version" {
		t.Errorf("a0 role = %q, want version", roles["a0"])
	}
}

func TestGroupIsOrderIndependentAndStable(t *testing.T) {
	docs := sampleDocs()
	first := NewGrouper().Group(docs)
	reversed := make([]Document, len(docs))
	for i := range docs {
		reversed[len(docs)-1-i] = docs[i]
	}
	second := NewGrouper().Group(reversed)
	if len(first) != len(second) {
		t.Fatalf("group count differs: %d vs %d", len(first), len(second))
	}
	for i := range first {
		if first[i].GroupID != second[i].GroupID {
			t.Fatalf("group IDs not stable under reordering: %s vs %s", first[i].GroupID, second[i].GroupID)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"2.0", "1.0", 1},
		{"1.0.1", "1.0.0", 1},
		{"3", "3.0", 0},
		{"", "1.0", -1},
	}
	for _, tc := range cases {
		if got := compareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("compareVersions(%q,%q)=%d want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func findGroupByLineage(groups []*DocumentGroup, lineage string) *DocumentGroup {
	for _, group := range groups {
		if group.LineageID == lineage {
			return group
		}
	}
	return nil
}
