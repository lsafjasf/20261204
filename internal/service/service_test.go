package service_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"fieldnormalizer/internal/mockdata"
	"fieldnormalizer/internal/service"
)

func newTestService(t *testing.T) (*service.Service, string) {
	t.Helper()
	bundle, err := mockdata.Load(os.DirFS("../.."), "mock")
	if err != nil {
		t.Fatalf("加载 mock 失败: %v", err)
	}
	dir := t.TempDir()
	svc, err := service.New(bundle, dir)
	if err != nil {
		t.Fatalf("创建服务失败: %v", err)
	}
	return svc, dir
}

func TestInitReportsAndFiles(t *testing.T) {
	svc, dir := newTestService(t)
	result, err := svc.Init()
	if err != nil {
		t.Fatalf("Init 失败: %v", err)
	}
	if result.Run.MissingCount != 5 || result.Run.ConflictCount != 3 {
		t.Fatalf("首版报告计数应为 缺失5/冲突3, got %d/%d",
			result.Run.MissingCount, result.Run.ConflictCount)
	}
	if _, err := svc.Init(); !errors.Is(err, service.ErrAlreadyInitialized) {
		t.Fatalf("重复 Init 应返回 ErrAlreadyInitialized, got %v", err)
	}
	for _, rel := range []string{
		"state/results.json", "reports/missing.json", "reports/conflicts.json",
		"history/mapping_events.jsonl", "history/runs.jsonl",
	} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
			t.Errorf("应有留存文件 %s: %v", rel, err)
		}
	}
	items := svc.VerifyAll()
	if len(items) != 5 {
		t.Fatalf("应有 5 篇核对结果, got %d", len(items))
	}
	for _, it := range items {
		if !it.Verified {
			t.Errorf("%s 指纹核对失败", it.DocID)
		}
	}
}

func TestIncrementalRecomputePreservesHistory(t *testing.T) {
	svc, _ := newTestService(t)
	if _, err := svc.Init(); err != nil {
		t.Fatalf("Init 失败: %v", err)
	}
	before := map[string]string{}
	for _, id := range svc.SortedDocIDs() {
		d, _ := svc.Document(id)
		before[id] = d.Checksum
	}

	result, err := svc.Recompute(service.RecomputeRequest{Spec: "v2"})
	if err != nil {
		t.Fatalf("Recompute v2 失败: %v", err)
	}
	if got := stringsJoin(result.Recomputed); got != "DOC-002,DOC-005" {
		t.Fatalf("重算集合应为 DOC-002,DOC-005, got %v", result.Recomputed)
	}
	if got := stringsJoin(result.Skipped); got != "DOC-001,DOC-003,DOC-004" {
		t.Fatalf("跳过集合应为 DOC-001,DOC-003,DOC-004, got %v", result.Skipped)
	}

	// 未受影响文档保持 r1 结果与指纹不变。
	for _, id := range []string{"DOC-001", "DOC-003", "DOC-004"} {
		d, _ := svc.Document(id)
		if d.SpecVersion != "2026.12.04-r1" || d.Checksum != before[id] {
			t.Errorf("%s 不应被重算: spec=%s checksum 变化", id, d.SpecVersion)
		}
	}
	d2, _ := svc.Document("DOC-002")
	if d2.SpecVersion != "2026.12.04-r2" {
		t.Errorf("DOC-002 应升到 r2, got %s", d2.SpecVersion)
	}
	oaPerm := d2.Fields["permission"].Conflict.Sides[2] // 记录按优先级排序，OA 最后
	if oaPerm.SourceID != "oa" || oaPerm.Value != "read-write" {
		t.Errorf("DOC-002 OA 权限应为 read-write, got %+v", oaPerm)
	}
	d5, _ := svc.Document("DOC-005")
	if d5.Fields["permission"].Status != "aligned" || d5.Fields["permission"].Value != "audit" {
		t.Errorf("DOC-005 审计应在 r2 命中候选并对齐, got %s/%s",
			d5.Fields["permission"].Status, d5.Fields["permission"].Value)
	}

	// 混合规范版本下全部结果仍可按各自产出规范快照核对。
	for _, it := range svc.VerifyAll() {
		if !it.Verified {
			t.Errorf("切换后 %s 核对失败 (%s)", it.DocID, it.SpecVersion)
		}
	}

	// 历史事件中 r1 旧映射与 r2 新映射必须同时存在，旧记录不得被覆盖。
	events, err := svc.Store().ReadEvents("DOC-002")
	if err != nil {
		t.Fatalf("读取历史事件失败: %v", err)
	}
	var oldRW, newRW bool
	for _, ev := range events {
		if ev.Field == "permission" && ev.SourceID == "oa" && ev.Raw == "rw" {
			if ev.SpecVersion == "2026.12.04-r1" && ev.Normalized == "write" {
				oldRW = true
			}
			if ev.SpecVersion == "2026.12.04-r2" && ev.Normalized == "read-write" {
				newRW = true
			}
		}
	}
	if !oldRW || !newRW {
		t.Fatalf("历史映射应同时保留 r1 write 与 r2 read-write: old=%v new=%v", oldRW, newRW)
	}
	runs, err := svc.Store().ReadRuns()
	if err != nil || len(runs) != 2 {
		t.Fatalf("应有 2 条运行记录, err=%v runs=%d", err, len(runs))
	}
}

func stringsJoin(ss []string) string {
	out := ""
	for i, s := range ss {
		if i > 0 {
			out += ","
		}
		out += s
	}
	return out
}
