package normalize_test

import (
	"os"
	"sort"
	"testing"

	"fieldnormalizer/internal/mockdata"
	"fieldnormalizer/internal/model"
	"fieldnormalizer/internal/normalize"
)

func loadBundle(t *testing.T) *mockdata.Bundle {
	t.Helper()
	b, err := mockdata.Load(os.DirFS("../.."), "mock")
	if err != nil {
		t.Fatalf("加载本地 mock 失败: %v", err)
	}
	return b
}

func docByID(t *testing.T, b *mockdata.Bundle, id string) model.RawDocument {
	t.Helper()
	for _, d := range b.Sources.Documents {
		if d.DocID == id {
			return d
		}
	}
	t.Fatalf("缺少文档 %s", id)
	return model.RawDocument{}
}

func TestParseHelpers(t *testing.T) {
	cases := []struct {
		raw  string
		sep  []string
		want string
		ok   bool
	}{
		{"2025年3月1日 至 2026年2月28日", []string{" 至 ", "至"}, "2025-03-01/2026-02-28", true},
		{"2025/03/01-2026/02/28", []string{" 至 ", "至", "~", "/", "-"}, "2025-03-01/2026-02-28", true},
		{"2024-01-01/2024-12-31", []string{"/", "-"}, "2024-01-01/2024-12-31", true},
		{"2025年5月1日", []string{" 至 ", "至"}, "2025-05-01", true},
		{"not-a-date", []string{"至"}, "", false},
	}
	for _, tc := range cases {
		_, got, ok := normalize.ParsePeriod(tc.raw, tc.sep)
		if ok != tc.ok || got != tc.want {
			t.Errorf("ParsePeriod(%q) = %q,%v want %q,%v", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
	versionCases := map[string]string{
		"v3.2.1": "3.2.1", "V3.2": "3.2.0", "2.0": "2.0.0", "1.4.0": "1.4.0",
	}
	for raw, want := range versionCases {
		got, ok := normalize.NormalizeVersion(raw)
		if !ok || got != want {
			t.Errorf("NormalizeVersion(%q) = %q,%v want %q", raw, got, ok, want)
		}
	}
	if _, ok := normalize.NormalizeVersion("beta"); ok {
		t.Error("非法版本应解析失败")
	}
}

func TestR1NormalizationExpectations(t *testing.T) {
	b := loadBundle(t)
	eng := normalize.New(b.Specs["v1"], b.Sources.Sources)

	d1 := eng.NormalizeDoc(docByID(t, b, "DOC-001"))
	checks := map[string]string{
		model.FieldTitle:           "员工差旅管理办法",
		model.FieldVersion:         "3.2.1",
		model.FieldEffectivePeriod: "2025-03-01/2026-02-28",
		model.FieldAuthor:          "wang.lei",
		model.FieldPermission:      "read",
	}
	for field, want := range checks {
		f := d1.Fields[field]
		if f.Status != model.StatusAligned || f.Value != want {
			t.Errorf("DOC-001.%s status=%s value=%q want aligned/%q", field, f.Status, f.Value, want)
		}
	}
	if got := d1.Fields[model.FieldTitle].Sources[0].Value; got != "员工差旅管理办法" {
		t.Errorf("标题前缀剥离异常: %q", got)
	}

	d2 := eng.NormalizeDoc(docByID(t, b, "DOC-002"))
	p2 := d2.Fields[model.FieldPermission]
	if p2.Status != model.StatusConflict || p2.Conflict == nil || len(p2.Conflict.Sides) != 3 {
		t.Fatalf("DOC-002 权限应为三方冲突, got status=%s conflict=%v", p2.Status, p2.Conflict != nil)
	}
	gotVals := map[string]string{}
	for _, side := range p2.Conflict.Sides {
		gotVals[side.SourceID] = side.Value
	}
	if gotVals["gitdocs"] != "admin" || gotVals["wiki"] != "read" || gotVals["oa"] != "write" {
		t.Errorf("DOC-002 r1 冲突侧值异常: %v", gotVals)
	}

	d3 := eng.NormalizeDoc(docByID(t, b, "DOC-003"))
	if d3.Fields[model.FieldTitle].Status != model.StatusConflict {
		t.Error("DOC-003 标题应为冲突（指南 vs 指引(试行)）")
	}

	d4 := eng.NormalizeDoc(docByID(t, b, "DOC-004"))
	author := d4.Fields[model.FieldAuthor]
	missingWiki := false
	for _, s := range author.Sources {
		if s.SourceID == "wiki" && !s.Present && s.Status == model.SourceMissing {
			missingWiki = true
		}
	}
	if !missingWiki {
		t.Error("DOC-004 wiki 作者缺失槽位未记录")
	}
	perm4 := d4.Fields[model.FieldPermission]
	if perm4.Status != model.StatusConflict {
		t.Errorf("DOC-004 权限应为冲突（guest 保留原值 vs read）, got %s", perm4.Status)
	}
	guest := perm4.Sources[0]
	if guest.SourceID != "gitdocs" || guest.Status != model.SourceUnmapped || guest.Value != "guest" {
		t.Errorf("DOC-004 guest 应 unmapped 并保留原值, got %+v", guest)
	}

	d5 := eng.NormalizeDoc(docByID(t, b, "DOC-005"))
	if d5.Fields[model.FieldVersion].Status != model.StatusMissing {
		t.Error("DOC-005 版本缺失应为 missing")
	}
	if d5.Fields[model.FieldPermission].Status != model.StatusUnmapped ||
		d5.Fields[model.FieldPermission].Value != "审计" {
		t.Error("DOC-005 r1 审计应未命中并保留原值")
	}
	if d5.Fields[model.FieldEffectivePeriod].Period.Start != "2025-05-01" ||
		d5.Fields[model.FieldEffectivePeriod].Period.End != "" {
		t.Error("DOC-005 单日生效期解析错误")
	}
}

func TestDeterministicFingerprint(t *testing.T) {
	b := loadBundle(t)
	eng := normalize.New(b.Specs["v1"], b.Sources.Sources)
	d1 := eng.NormalizeDoc(docByID(t, b, "DOC-002"))
	d2 := eng.NormalizeDoc(docByID(t, b, "DOC-002"))
	if d1.Checksum != d2.Checksum {
		t.Fatal("相同输入与规范的指纹必须确定")
	}
	if d1.Checksum == "" || len(d1.Checksum) != 64 {
		t.Fatalf("指纹应为 SHA-256 hex, got %q", d1.Checksum)
	}
}

func TestDiffV2AffectsOnlyTwoDocs(t *testing.T) {
	b := loadBundle(t)
	impact := normalize.DiffSpecs(b.Specs["v1"], b.Specs["v2"])
	if len(impact.ChangedAliasIDs) != 0 || len(impact.ChangedRuleIDs) != 0 {
		t.Errorf("r2 不应改别名/过程规则, aliases=%v rules=%v", impact.ChangedAliasIDs, impact.ChangedRuleIDs)
	}
	changes := map[string]model.TokenChange{}
	for _, tc := range impact.TokenChanges {
		changes[tc.Field+":"+tc.Token] = tc
	}
	rw, ok := changes["permission:rw"]
	if !ok || rw.Change != "changed" || rw.OldCanonical != "write" || rw.NewCanonical != "read-write" {
		t.Errorf("rw 令牌变化不符合预期: %+v", rw)
	}
	if _, ok := changes["permission:审计"]; !ok {
		t.Error("应检测到新增令牌 permission:审计")
	}
	affected := impact.AffectedDocIDs(b.Sources.Documents, b.Specs["v2"])
	got := []string{}
	for id := range affected {
		got = append(got, id)
	}
	sort.Strings(got)
	want := []string{"DOC-002", "DOC-005"}
	if len(got) != len(want) {
		t.Fatalf("受影响文档=%v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("受影响文档=%v want %v", got, want)
		}
	}
}
