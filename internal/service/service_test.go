package service

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kbtestgen/internal/model"
)

const mockDir = "../../mock"

func newTestService(t *testing.T) (*Service, string) {
	t.Helper()
	dataDir := t.TempDir()
	svc, err := New(dataDir, mockDir)
	if err != nil {
		t.Fatalf("New service: %v", err)
	}
	svc.WithClock(func() time.Time { return time.Date(2026, 12, 4, 1, 0, 0, 0, time.UTC) })
	return svc, dataDir
}

func TestGenerateReviewGateAndRegression(t *testing.T) {
	svc, dataDir := newTestService(t)

	batch, err := svc.Generate(model.Scope{Name: "基线"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if batch.Counts.Total != 16 || batch.Counts.Quarantined != 2 || batch.Counts.Pending != 14 {
		t.Fatalf("基线计数错误: %+v", batch.Counts)
	}

	if summaries, err := svc.ListBatches(); err != nil || len(summaries) != 1 {
		t.Fatalf("ListBatches: %v len=%d", err, len(summaries))
	}

	// 人工批准 S-001 后才进入回归集。
	approved, err := svc.Review(batch.ID, "S-001", "approve", "审核员甲", "证据齐全")
	if err != nil {
		t.Fatalf("Review approve: %v", err)
	}
	if approved.Status != model.StatusApproved || approved.Review.Reviewer != "审核员甲" {
		t.Fatalf("审核结果错误: %+v", approved.Review)
	}
	reg, err := svc.Regression()
	if err != nil {
		t.Fatal(err)
	}
	if len(reg.Samples) != 1 || reg.Samples[0].Fingerprint != approved.Fingerprint {
		t.Fatalf("批准后回归集应有 1 条指纹匹配样本: %+v", reg.Samples)
	}
	if reg.Samples[0].Evidence == nil || reg.Samples[0].Evidence.Quote == "" ||
		reg.Samples[0].Source.SeedID != "SEED-A-01" {
		t.Fatal("回归样本必须携带期望证据与样本来源")
	}

	// 隔离样本不能审核。
	if _, err := svc.Review(batch.ID, "S-009", "approve", "x", ""); !errors.Is(err, ErrQuarantined) {
		t.Fatalf("隔离样本审核应返回 ErrQuarantined，得到 %v", err)
	}
	// 不存在的批次/样本。
	if _, err := svc.Review("B-NOPE", "S-001", "approve", "x", ""); !errors.Is(err, ErrBatchNotFound) {
		t.Fatalf("未知批次应 ErrBatchNotFound: %v", err)
	}
	if _, err := svc.Review(batch.ID, "S-999", "approve", "x", ""); !errors.Is(err, ErrSampleNotFound) {
		t.Fatalf("未知样本应 ErrSampleNotFound: %v", err)
	}
	if _, err := svc.Review(batch.ID, "S-002", "maybe", "x", ""); !errors.Is(err, ErrBadDecision) {
		t.Fatalf("非法决策应 ErrBadDecision: %v", err)
	}

	// 改判驳回：已入回归集的样本必须移出。
	if _, err := svc.Review(batch.ID, "S-001", "reject", "审核员甲", "改判"); err != nil {
		t.Fatal(err)
	}
	reg, _ = svc.Regression()
	if len(reg.Samples) != 0 {
		t.Fatalf("驳回后回归集应清空该样本，实际 %d", len(reg.Samples))
	}
	reloaded, err := svc.GetBatch(batch.ID)
	if err != nil {
		t.Fatal(err)
	}
	var s1 *model.Sample
	for _, s := range reloaded.Samples {
		if s.ID == "S-001" {
			s1 = s
		}
	}
	if s1.Status != model.StatusRejected || s1.Review.Decision != model.StatusRejected {
		t.Fatalf("批次内样本状态应持久化为 rejected: %+v", s1.Review)
	}

	// 隔离记录与审计事件留存。
	records, err := svc.QuarantineRecords()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("隔离记录应为 2 条，得到 %d", len(records))
	}
	events, err := svc.Events()
	if err != nil {
		t.Fatal(err)
	}
	// 1 条 batch_created + 2 条成功审核（批准、改判驳回）；失败审核不写事件。
	if len(events) != 3 {
		t.Fatalf("审计事件应为 3 条，得到 %d: %+v", len(events), events)
	}

	// 批次 JSON 文件确在磁盘且含证据/来源。
	raw, err := os.ReadFile(filepath.Join(dataDir, "batches", "batch-"+batch.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte(`"evidence"`)) || !bytes.Contains(raw, []byte(`"source"`)) {
		t.Fatal("批次 JSON 未留存 evidence/source")
	}
}

func TestImportMaterialThenOnlyRelatedTests(t *testing.T) {
	svc, dataDir := newTestService(t)

	result, err := svc.ImportMaterialFile(filepath.Join(mockDir, "incoming", "onboarding-v2.json"))
	if err != nil {
		t.Fatalf("导入资料: %v", err)
	}
	if len(result.DocIDs) != 1 || result.DocIDs[0] != "DOC-ONB-002" || len(result.SeedIDs) != 2 {
		t.Fatalf("导入结果错误: %+v", result)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "materials", "DOC-ONB-002.json")); err != nil {
		t.Errorf("资料文件未留存: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "mock-seeds", "DOC-ONB-002.seeds.json")); err != nil {
		t.Errorf("关联种子覆盖未按规范命名留存: %v", err)
	}

	cat, err := svc.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	if cat.Doc("DOC-ONB-002") == nil {
		t.Fatal("合并目录缺少新资料")
	}

	// 新增资料后只补相关测试：精确 material 范围只产出 2 条专属样本。
	inc, err := svc.Generate(model.Scope{Name: "新增接入2.0", MaterialIDs: []string{"DOC-ONB-002"}})
	if err != nil {
		t.Fatal(err)
	}
	if inc.Counts.Total != 2 || inc.Counts.Answerable != 1 || inc.Counts.Refuse != 1 || inc.Counts.Quarantined != 0 {
		t.Fatalf("增量批次计数错误: %+v", inc.Counts)
	}
	for _, s := range inc.Samples {
		if s.Source.MaterialID != "DOC-ONB-002" || s.Topic != "onboarding" {
			t.Fatalf("增量样本越界: %s %s", s.ID, s.Source.MaterialID)
		}
	}

	// 人工批准增量批次全部待审 → 进入回归集。
	updated, approved, err := svc.ApproveAllPending(inc.ID, "回归管理员")
	if err != nil || approved != 2 {
		t.Fatalf("一键批准: approved=%d err=%v", approved, err)
	}
	if updated.Counts.Approved != 2 {
		t.Fatalf("批准计数错误: %+v", updated.Counts)
	}
	reg, _ := svc.Regression()
	if len(reg.Samples) != 2 {
		t.Fatalf("回归集应有 2 条增量样本，得到 %d", len(reg.Samples))
	}

	// 同一资料再次生成：与已批准回归集重复，全部隔离。
	again, err := svc.Generate(model.Scope{MaterialIDs: []string{"DOC-ONB-002"}, Name: "重复增量"})
	if err != nil {
		t.Fatal(err)
	}
	if again.Counts.Quarantined != 2 {
		t.Fatalf("重复增量应全部隔离: %+v", again.Counts)
	}
	for _, s := range again.Samples {
		if !containsReasonLocal(s.Quarantine.Reasons, model.ReasonDuplicate) {
			t.Errorf("%s 应因重复隔离: %v", s.ID, s.Quarantine.Reasons)
		}
	}

	// 全量生成时，基础坏种子与新增重复种子都会被隔离。
	full, err := svc.Generate(model.Scope{Name: "导入后全量"})
	if err != nil {
		t.Fatal(err)
	}
	if full.Counts.Total != 18 {
		t.Fatalf("导入后全量种子 = %d, 期望 18", full.Counts.Total)
	}
	if full.Counts.Quarantined != 4 {
		t.Fatalf("全量隔离数 = %d, 期望 4（基线重复/泄露 2 + 新增样本与回归集重复 2）: %+v",
			full.Counts.Quarantined, full.Counts)
	}
}

func TestImportMaterialValidation(t *testing.T) {
	svc, _ := newTestService(t)
	if _, err := svc.ImportMaterialBytes([]byte(`{bad json`), "bad.json"); err == nil {
		t.Fatal("非法资料应导入失败")
	}
	badDoc := `{"id":"DOC-BAD","title":"坏资料","topic":"x","version":"1.0.0","permission":"public"}`
	if _, err := svc.ImportMaterialBytes([]byte(badDoc), "bad.json"); err == nil {
		t.Fatal("缺少 sections 的资料应导入失败")
	}
	if _, err := svc.ImportMaterialFile(filepath.Join(mockDir, "no-such-file.json")); err == nil {
		t.Fatal("不存在的资料文件应报错")
	}
}

func containsReasonLocal(reasons []string, want string) bool {
	for _, r := range reasons {
		if r == want {
			return true
		}
	}
	return false
}
