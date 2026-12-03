package knowledge

import (
	"errors"
	"testing"
	"time"
)

func testDate(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func buildTestCatalog() *Catalog {
	v1Expire := testDate("2025-07-01")
	v2Expire := testDate("2026-01-01")
	versions := []*Version{
		{
			ID: "v1", DocumentID: "doc-a",
			EffectiveFrom: testDate("2025-01-01"), ExpiredAt: &v1Expire,
			Fragments: []*Fragment{{ID: "f1", VersionID: "v1"}},
		},
		{
			ID: "v2", DocumentID: "doc-a", Replaces: "v1",
			EffectiveFrom: testDate("2025-07-01"), ExpiredAt: &v2Expire,
			Fragments: []*Fragment{{ID: "f2", VersionID: "v2"}},
		},
		{
			ID: "v3", DocumentID: "doc-a", Replaces: "v2",
			EffectiveFrom: testDate("2026-01-01"), ExpiredAt: nil,
			Fragments: []*Fragment{{ID: "f3", VersionID: "v3"}},
		},
	}
	return NewCatalog(versions, MockReplacementDecider{})
}

func TestVersionEffectiveAt_Boundaries(t *testing.T) {
	v := &Version{
		EffectiveFrom: testDate("2025-01-01"),
		ExpiredAt:     ptrTime(testDate("2025-07-01")),
	}
	cases := []struct {
		at   string
		want bool
	}{
		{"2024-12-31", false}, // 生效前
		{"2025-01-01", true},  // 生效当天，左闭
		{"2025-06-30", true},  // 区间内
		{"2025-07-01", false}, // 失效当天，右开
	}
	for _, tc := range cases {
		if got := v.EffectiveAt(testDate(tc.at)); got != tc.want {
			t.Errorf("EffectiveAt(%s) = %v, want %v", tc.at, got, tc.want)
		}
	}
}

func ptrTime(t time.Time) *time.Time { return &t }

func TestSelectVersion_HistoricalPoints(t *testing.T) {
	c := buildTestCatalog()
	cases := []struct {
		at      string
		wantID  string
		wantErr error
	}{
		{"2024-12-31", "", ErrNoVersion},
		{"2025-06-01", "v1", nil},
		{"2025-07-01", "v2", nil}, // 切换当天取新版本
		{"2025-08-01", "v2", nil},
		{"2026-01-01", "v3", nil},
		{"2026-06-01", "v3", nil}, // v3 无失效期，持续有效
	}
	for _, tc := range cases {
		got, err := SelectVersion(c, "doc-a", testDate(tc.at))
		if !errors.Is(err, tc.wantErr) {
			t.Fatalf("at=%s err=%v, want %v", tc.at, err, tc.wantErr)
		}
		if err == nil && got.ID != tc.wantID {
			t.Errorf("at=%s version=%s, want %s", tc.at, got.ID, tc.wantID)
		}
	}
}

func TestSelectVersion_ConflictWhenNoReplacementLink(t *testing.T) {
	versions := []*Version{
		{ID: "x1", DocumentID: "doc-x", EffectiveFrom: testDate("2025-01-01")},
		{ID: "x2", DocumentID: "doc-x", EffectiveFrom: testDate("2025-02-01")},
	}
	c := NewCatalog(versions, MockReplacementDecider{})
	_, err := SelectVersion(c, "doc-x", testDate("2025-03-01"))
	if !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("want ErrVersionConflict, got %v", err)
	}
}

func TestReplacementDecider_TransitiveChain(t *testing.T) {
	c := buildTestCatalog()
	v1 := c.ByID("v1")
	v3 := c.ByID("v3")
	decider := MockReplacementDecider{}
	if !decider.Replaces(c, v1, v3, testDate("2026-02-01")) {
		t.Fatal("v3 应通过传递替换链替换 v1")
	}
	if decider.Replaces(c, v3, v1, testDate("2026-02-01")) {
		t.Fatal("v1 不可能替换 v3")
	}
}
