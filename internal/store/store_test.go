package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kbtestgen/internal/model"
)

func TestBatchRegressionAndJSONL(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	sample := &model.Sample{
		ID: "S-001", BatchID: "B-1", Kind: model.KindAnswerable,
		Status: model.StatusPending, Question: "测试问题？", Topic: "billing",
		PrincipalRole: "customer", Permission: model.PermPublic, DocID: "DOC-BIL-001",
		DocVersion: "2.3.0", Fingerprint: "fp123", CreatedAt: "2026-12-04T01:00:00Z",
		Evidence: &model.Evidence{Type: model.EvidenceDocument, DocID: "DOC-BIL-001", Quote: "证据引文", ExpectedAnswer: "参考答案"},
		Source:   model.SampleSource{Origin: "mock_seed", SeedID: "SEED-A-01", SeedFile: "mock/seeds.json", BatchID: "B-1"},
	}
	batch := &model.Batch{
		ID: "B-1", Name: "测试批", CreatedAt: "2026-12-04T01:00:00Z",
		Counts:  model.BatchCounts{Total: 1, Answerable: 1, Pending: 1},
		Samples: []*model.Sample{sample},
	}

	if err := st.SaveBatch(batch); err != nil {
		t.Fatalf("SaveBatch: %v", err)
	}
	loaded, err := st.LoadBatch("B-1")
	if err != nil {
		t.Fatalf("LoadBatch: %v", err)
	}
	if loaded.Samples[0].Evidence.Quote != "证据引文" || loaded.Samples[0].Source.SeedID != "SEED-A-01" {
		t.Fatalf("证据/来源未完整往返: %+v", loaded.Samples[0])
	}

	// JSON 文件中必须能直接看到 evidence 与 source 字段。
	raw, err := os.ReadFile(st.BatchPath("B-1"))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"evidence"`, `"source"`, `"expected_answer"`} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("批次 JSON 缺少留存字段 %s", key)
		}
	}
	if entries, _ := os.ReadDir(filepath.Join(st.Root(), "batches")); len(entries) != 1 {
		t.Fatalf("批次目录应有 1 个文件，得到 %d", len(entries))
	}
	if leftovers, _ := filepath.Glob(filepath.Join(st.Root(), "batches", ".tmp-*")); len(leftovers) != 0 {
		t.Errorf("原子写残留临时文件: %v", leftovers)
	}

	reg := &model.RegressionSet{UpdatedAt: "now", Samples: []*model.Sample{sample}}
	if err := st.SaveRegression(reg); err != nil {
		t.Fatal(err)
	}
	gotReg, err := st.LoadRegression()
	if err != nil || len(gotReg.Samples) != 1 || gotReg.Samples[0].Fingerprint != "fp123" {
		t.Fatalf("回归集往返错误: %+v err=%v", gotReg, err)
	}

	if err := st.AppendQuarantine(&model.QuarantineRecord{BatchID: "B-1", SampleID: "S-009", Reasons: []string{model.ReasonDuplicate}}); err != nil {
		t.Fatal(err)
	}
	records, err := st.ListQuarantine()
	if err != nil || len(records) != 1 || records[0].Reasons[0] != model.ReasonDuplicate {
		t.Fatalf("隔离 JSONL 往返错误: %+v", records)
	}

	if err := st.AppendEvent(&model.Event{Type: "batch_created", BatchID: "B-1"}); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendEvent(&model.Event{Type: "review_decision", BatchID: "B-1"}); err != nil {
		t.Fatal(err)
	}
	events, err := st.ListEvents()
	if err != nil || len(events) != 2 || events[0].Seq != 1 || events[1].Seq != 2 {
		t.Fatalf("事件序号应单调递增: %+v", events)
	}

	saved, err := st.SaveMaterialRaw("DOC-X.json", []byte(`{"id":"DOC-X"}`))
	if err != nil || filepath.Base(saved) != "DOC-X.json" {
		t.Fatalf("保存资料失败: %v %s", err, saved)
	}
	overlay, err := st.SaveSeedOverlay("DOC-X", []*model.Seed{{ID: "S1"}})
	if err != nil || filepath.Base(overlay) != "DOC-X.seeds.json" {
		t.Fatalf("保存种子覆盖命名错误: %v %s", err, overlay)
	}
}

func TestLoadMissingRegressionIsEmpty(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reg, err := st.LoadRegression()
	if err != nil {
		t.Fatal(err)
	}
	if len(reg.Samples) != 0 {
		t.Fatal("缺失回归集应返回空集合")
	}
	if _, err := st.LoadBatch("missing"); !os.IsNotExist(err) {
		t.Fatalf("缺失批次应返回 NotExist，得到 %v", err)
	}
}
