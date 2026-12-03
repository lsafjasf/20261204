package generate

import (
	"os"
	"testing"
	"time"

	"kbtestgen/internal/mockdata"
	"kbtestgen/internal/model"
)

const mockDir = "../../mock"

func testCatalog(t *testing.T) *mockdata.Catalog {
	t.Helper()
	cat, err := mockdata.LoadMockDir(mockDir)
	if err != nil {
		t.Fatalf("加载 mock: %v", err)
	}
	return cat
}

func fixedTime() time.Time { return time.Date(2026, 12, 4, 1, 0, 0, 0, time.UTC) }

func TestNormalizeAndLeak(t *testing.T) {
	cases := map[string]string{
		"付款后多久内可以申请无理由退款？": "付款后多久内可以申请无理由退款",
		"请问付款后 7 天内，可以吗？":  "请问付款后7天内可以吗",
		"  Hello, World! ": "helloworld",
	}
	for in, want := range cases {
		if got := NormalizeQuestion(in); got != want {
			t.Errorf("NormalizeQuestion(%q) = %q, want %q", in, got, want)
		}
	}
	leaked := LeakedSpans(NormalizeQuestion("请问付款后7天内可以无理由退款吗"), []string{"7 天", "不存在片段"})
	if len(leaked) != 1 || leaked[0] != "7 天" {
		t.Fatalf("泄露片段检测异常: %v", leaked)
	}
	if leaked := LeakedSpans(NormalizeQuestion("如何开启两步验证"), []string{"P1"}); len(leaked) != 0 {
		t.Fatalf("短片段/未出现不应报泄露: %v", leaked)
	}
}

func TestBuildFullBaselineQuarantine(t *testing.T) {
	cat := testCatalog(t)
	out := Build(model.Scope{Name: "基线"}, cat, ExistingIndex{}, fixedTime(), "B-TEST")
	if len(out.Samples) != 16 {
		t.Fatalf("样本数 = %d, 期望 16", len(out.Samples))
	}
	counts := Summarize(out.Samples, out.SeedsSkippedMaterial)
	if counts.Answerable != 10 || counts.Refuse != 6 {
		t.Fatalf("类型计数错误: %+v", counts)
	}
	if counts.Pending != 14 || counts.Quarantined != 2 {
		t.Fatalf("状态计数错误: %+v", counts)
	}

	byID := map[string]*model.Sample{}
	for _, s := range out.Samples {
		byID[s.ID] = s
		if s.BatchID != "B-TEST" || s.Source.BatchID != "B-TEST" {
			t.Errorf("样本 %s 未携带批次 ID", s.ID)
		}
		if s.Source.SeedID == "" || s.Source.SeedFile == "" {
			t.Errorf("样本 %s 缺少来源留存", s.ID)
		}
	}

	dup := byID["S-009"]
	if dup.Status != model.StatusQuarantined || !containsReason(dup.Quarantine.Reasons, model.ReasonDuplicate) {
		t.Fatalf("S-009 应为重复隔离: %+v", dup.Quarantine)
	}
	if dup.Quarantine.DuplicateOf != "S-001" {
		t.Errorf("重复指向 = %q, 期望 S-001", dup.Quarantine.DuplicateOf)
	}
	leak := byID["S-010"]
	if leak.Status != model.StatusQuarantined || !containsReason(leak.Quarantine.Reasons, model.ReasonAnswerLeak) {
		t.Fatalf("S-010 应为泄露隔离: %+v", leak.Quarantine)
	}

	// 干净的应答题必须带文档段落证据。
	for _, id := range []string{"S-001", "S-008"} {
		s := byID[id]
		if s.Kind != model.KindAnswerable || s.Evidence == nil || s.Evidence.Type != model.EvidenceDocument {
			t.Errorf("%s 证据类型错误: %+v", id, s.Evidence)
		}
		if s.Evidence.Quote == "" || len(s.Evidence.AnswerSpans) == 0 {
			t.Errorf("%s 缺少引文或答案片段", id)
		}
	}
	// S-008 是 admin 读取机密文档的应答题。
	if byID["S-008"].PrincipalRole != "admin" || byID["S-008"].Permission != model.PermConfidential {
		t.Errorf("S-008 权限维度错误: role=%s perm=%s", byID["S-008"].PrincipalRole, byID["S-008"].Permission)
	}

	// 六类拒答题证据类型与原因一一对应。
	wantEvidence := map[string]string{
		"S-011": model.EvidenceACL,      // R-01 customer vs confidential
		"S-012": model.EvidenceACL,      // R-02 anonymous vs internal
		"S-013": model.EvidenceVersions, // R-03 9.9.9
		"S-014": model.EvidenceVersions, // R-04 0.9.0 withdrawn
		"S-015": model.EvidenceTopics,   // R-05 hr
		"S-016": model.EvidenceTopics,   // R-06 recipes
	}
	for id, evType := range wantEvidence {
		s := byID[id]
		if s.Kind != model.KindRefuse || s.Evidence == nil || s.Evidence.Type != evType {
			t.Errorf("%s 拒答证据错误: kind=%s ev=%+v", id, s.Kind, s.Evidence)
		}
		if s.Evidence.Quote == "" {
			t.Errorf("%s 拒答证据缺少说明", id)
		}
	}
	acl := byID["S-011"].Evidence
	if acl.PolicyRef != "mock/roles.json#roles/customer" || len(acl.RoleMayRead) != 1 || acl.Permission != "confidential" {
		t.Errorf("ACL 证据内容错误: %+v", acl)
	}
	versionEv := byID["S-013"].Evidence
	if len(versionEv.AvailableVersions) != 2 || versionEv.Withdrawn {
		t.Errorf("9.9.9 版本目录证据错误: %+v", versionEv)
	}
	withdrawnEv := byID["S-014"].Evidence
	if !withdrawnEv.Withdrawn || len(withdrawnEv.AvailableVersions) != 1 {
		t.Errorf("0.9.0 撤回证据错误: %+v", withdrawnEv)
	}
}

func TestScopeFilters(t *testing.T) {
	cat := testCatalog(t)

	t.Run("topic security", func(t *testing.T) {
		out := Build(model.Scope{Topics: []string{"security"}}, cat, ExistingIndex{}, fixedTime(), "B")
		if len(out.Samples) != 4 {
			t.Fatalf("security 样本数 = %d, 期望 4", len(out.Samples))
		}
		for _, s := range out.Samples {
			if s.Topic != "security" {
				t.Errorf("越界主题: %s", s.Topic)
			}
		}
		if out.Samples[2].Source.SeedID != "SEED-A-08" || out.Samples[3].Source.SeedID != "SEED-R-01" {
			t.Errorf("security 种子顺序错误: %s, %s", out.Samples[2].Source.SeedID, out.Samples[3].Source.SeedID)
		}
	})

	t.Run("role admin only", func(t *testing.T) {
		out := Build(model.Scope{Roles: []string{"admin"}}, cat, ExistingIndex{}, fixedTime(), "B")
		if len(out.Samples) != 1 || out.Samples[0].Source.SeedID != "SEED-A-08" {
			t.Fatalf("admin 范围应只有 SEED-A-08: %+v", out.Samples)
		}
	})

	t.Run("version 2.3.0", func(t *testing.T) {
		out := Build(model.Scope{Versions: []string{"2.3.0"}}, cat, ExistingIndex{}, fixedTime(), "B")
		if len(out.Samples) != 4 {
			t.Fatalf("2.3.0 样本数 = %d, 期望 4（含两条坏种子）", len(out.Samples))
		}
		for _, s := range out.Samples {
			if s.DocVersion != "2.3.0" {
				t.Errorf("版本过滤越界: %s", s.DocVersion)
			}
		}
		if Summarize(out.Samples, 0).Quarantined != 2 {
			t.Error("2.3.0 批次应包含重复与泄露两条隔离")
		}
	})

	t.Run("material without import yields nothing", func(t *testing.T) {
		out := Build(model.Scope{MaterialIDs: []string{"DOC-ONB-002"}}, cat, ExistingIndex{}, fixedTime(), "B")
		if len(out.Samples) != 0 {
			t.Fatalf("资料未导入时不应生成样本，得到 %d", len(out.Samples))
		}
	})
}

func TestScopeMaterialOnlyRelated(t *testing.T) {
	cat := testCatalog(t)
	raw := mustRead(t, "../../mock/incoming/onboarding-v2.json")
	docs, seeds, err := mockdata.ParseMaterial(raw)
	if err != nil {
		t.Fatal(err)
	}
	cat.Documents = append(cat.Documents, docs...)
	for _, seed := range seeds {
		cat.Seeds = append(cat.Seeds, seed)
		cat.SeedFiles[seed.ID] = "mock/incoming/onboarding-v2.json#seeds"
	}

	out := Build(model.Scope{MaterialIDs: []string{"DOC-ONB-002"}}, cat, ExistingIndex{}, fixedTime(), "B-IN")
	if len(out.Samples) != 2 {
		t.Fatalf("新增资料相关样本 = %d, 期望 2", len(out.Samples))
	}
	kinds := map[string]bool{}
	for _, s := range out.Samples {
		if s.Source.MaterialID != "DOC-ONB-002" || s.DocID != "DOC-ONB-002" {
			t.Errorf("样本未限定在新资料: %+v", s.Source)
		}
		kinds[s.Kind] = true
	}
	if !kinds[model.KindAnswerable] || !kinds[model.KindRefuse] {
		t.Fatalf("增量批次应同时含应答题与拒答题: %+v", kinds)
	}
}

func TestCrossBatchDuplicateIndex(t *testing.T) {
	cat := testCatalog(t)
	first := Build(model.Scope{}, cat, ExistingIndex{}, fixedTime(), "B1")
	index := ExistingIndex{Fingerprints: map[string]string{}}
	for _, s := range first.Samples {
		if s.Status != model.StatusQuarantined {
			index.Fingerprints[s.Fingerprint] = "batch:B1/" + s.ID
		}
	}
	second := Build(model.Scope{}, cat, index, fixedTime(), "B2")
	firstQuestion := second.Samples[0] // 排序后第一条仍是 SEED-A-01
	if firstQuestion.Status != model.StatusQuarantined ||
		!containsReason(firstQuestion.Quarantine.Reasons, model.ReasonDuplicate) ||
		firstQuestion.Quarantine.DuplicateOf != "batch:B1/S-001" {
		t.Fatalf("跨批次重复应隔离并指向历史样本: %+v", firstQuestion.Quarantine)
	}
}

func containsReason(reasons []string, want string) bool {
	for _, r := range reasons {
		if r == want {
			return true
		}
	}
	return false
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s: %v", path, err)
	}
	return raw
}
