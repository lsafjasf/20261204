package mockdata

import (
	"os"
	"path/filepath"
	"testing"

	"kbtestgen/internal/model"
)

const mockDir = "../../mock"

func TestLoadMockDirIntegrity(t *testing.T) {
	cat, err := LoadMockDir(mockDir)
	if err != nil {
		t.Fatalf("加载 mock 失败: %v", err)
	}

	if len(cat.Roles.Roles) != 4 {
		t.Fatalf("角色数 = %d, 期望 4", len(cat.Roles.Roles))
	}
	customer := cat.Role("customer")
	if customer == nil || !customer.CanRead(model.PermPublic) || customer.CanRead(model.PermInternal) {
		t.Fatalf("customer 权限矩阵错误: %+v", customer)
	}
	support := cat.Role("support")
	if support == nil || !support.CanRead(model.PermInternal) || support.CanRead(model.PermConfidential) {
		t.Fatalf("support 权限矩阵错误: %+v", support)
	}
	admin := cat.Role("admin")
	if admin == nil || !admin.CanRead(model.PermConfidential) {
		t.Fatalf("admin 应可读 confidential: %+v", admin)
	}

	if len(cat.Documents) != 5 {
		t.Fatalf("基础文档数 = %d, 期望 5", len(cat.Documents))
	}
	for _, id := range []string{"DOC-BIL-001", "DOC-BIL-002", "DOC-ONB-001", "DOC-SEC-001", "DOC-SEC-002"} {
		if cat.Doc(id) == nil {
			t.Errorf("缺少文档 %s", id)
		}
	}

	if len(cat.Seeds) != 16 {
		t.Fatalf("种子数 = %d, 期望 16（10 应答题 + 6 拒答题）", len(cat.Seeds))
	}
	kindCount := map[string]int{}
	for _, seed := range cat.Seeds {
		kindCount[seed.Kind]++
		if cat.SeedFiles[seed.ID] == "" {
			t.Errorf("种子 %s 缺少来源文件指针", seed.ID)
		}
	}
	if kindCount[model.KindAnswerable] != 10 || kindCount[model.KindRefuse] != 6 {
		t.Fatalf("种子类型计数异常: %+v", kindCount)
	}

	got := cat.VersionsForTopic("billing")
	if len(got) != 2 || got[0] != "1.8.0" || got[1] != "2.3.0" {
		t.Fatalf("billing 版本目录 = %v", got)
	}
	if versions := cat.VersionsForTopic("onboarding"); len(versions) != 1 || versions[0] != "1.4.0" {
		t.Fatalf("onboarding 版本目录 = %v", versions)
	}
	if _, withdrawn := cat.WithdrawnVersion("onboarding", "0.9.0"); !withdrawn {
		t.Error("onboarding 0.9.0 应标记为已撤回")
	}
	if _, withdrawn := cat.WithdrawnVersion("billing", "9.9.9"); withdrawn {
		t.Error("billing 9.9.9 不应在撤回清单中（它是不存在版本）")
	}
	if cat.TopicLabel("billing") != "账单与退款" {
		t.Errorf("主题标签解析错误: %s", cat.TopicLabel("billing"))
	}
}

func TestParseMaterialPackage(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(mockDir, "incoming", "onboarding-v2.json"))
	if err != nil {
		t.Fatal(err)
	}
	docs, seeds, err := ParseMaterial(raw)
	if err != nil {
		t.Fatalf("解析资料包失败: %v", err)
	}
	if len(docs) != 1 || docs[0].ID != "DOC-ONB-002" {
		t.Fatalf("资料文档解析错误: %+v", docs)
	}
	if docs[0].Perm != model.PermInternal || docs[0].Version != "2.0.0" {
		t.Fatalf("新增资料维度错误: %s@%s %s", docs[0].ID, docs[0].Version, docs[0].Perm)
	}
	if len(seeds) != 2 || seeds[0].ID != "SEED-IN-A-01" || seeds[1].ID != "SEED-IN-R-01" {
		t.Fatalf("资料包关联种子解析错误: %+v", seeds)
	}
}

func TestParseMaterialRejectsBadDocument(t *testing.T) {
	if _, _, err := ParseMaterial([]byte(`{"id":"X","title":"t","topic":"x"}`)); err == nil {
		t.Fatal("缺少 version/permission/sections 的文档应校验失败")
	}
	if _, _, err := ParseMaterial([]byte(`{not json`)); err == nil {
		t.Fatal("非法 JSON 应报错")
	}
}
