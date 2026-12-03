package store_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lsafjasf/20261204/internal/model"
	"github.com/lsafjasf/20261204/internal/store"
)

func sampleRecord(id, reason string) *model.SwitchRecord {
	now := time.Now().UTC()
	return &model.SwitchRecord{
		ID: id, Status: "completed",
		Task:        model.Task{ID: "T-1", Type: "invoice_processing"},
		FromAgentID: "agent-delta", ToAgentID: "agent-beta",
		Reason:  model.SwitchReason{Code: reason, Detail: "健康度下降，切换到更优执行者"},
		Context: model.HandoffContext{TaskID: "T-1", TaskType: "invoice_processing", Phase: "validate"},
		UnfinishedActions: []model.UnfinishedAction{
			{ID: "ACT-1", Title: "开具发票 INV-001", SideEffectKey: "billing:invoice:INV-001", Status: "in_progress", Progress: 0.5, OwnerAgentID: "agent-beta"},
		},
		CreatedAt: now, CompletedAt: now,
		Receipt: &model.Receipt{ReceiptID: "RCPT-" + id, RecordID: id, Algorithm: "sha256", Checksum: "sha256:abc", IssuedAt: now},
	}
}

func TestAppendAndReopenPersistsReasonAndActions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "switch_records.json")

	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("Open 失败: %v", err)
	}
	if st.Count() != 0 {
		t.Fatalf("新存储应为空，实际 %d", st.Count())
	}
	rec := sampleRecord("SW-0001", "health_degraded")
	if err := st.Append(rec); err != nil {
		t.Fatalf("Append 失败: %v", err)
	}
	if err := st.Append(sampleRecord("SW-0002", "cost_optimization")); err != nil {
		t.Fatalf("第二次 Append 失败: %v", err)
	}
	if err := st.Append(rec); err == nil {
		t.Fatal("重复 ID 应被拒绝")
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 JSON 文件失败: %v", err)
	}
	text := string(raw)
	for _, want := range []string{"health_degraded", "健康度下降", "开具发票 INV-001", "billing:invoice:INV-001", "SW-0001", "RCPT-SW-0001"} {
		if !strings.Contains(text, want) {
			t.Errorf("JSON 文件应包含 %q", want)
		}
	}

	reopened, err := store.Open(path)
	if err != nil {
		t.Fatalf("重新打开失败: %v", err)
	}
	if reopened.Count() != 2 {
		t.Fatalf("重开后应有 2 条记录，实际 %d", reopened.Count())
	}
	got, ok := reopened.Get("SW-0001")
	if !ok {
		t.Fatal("重开后找不到 SW-0001")
	}
	if got.Reason.Code != "health_degraded" || len(got.UnfinishedActions) != 1 {
		t.Fatalf("持久化内容丢失: %+v", got)
	}
}

func TestOpenMissingFileCreatesValidJSONArray(t *testing.T) {
	path := filepath.Join(t.TempDir(), "records.json")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Count() != 0 {
		t.Fatal("应为空存储")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(raw)) != "[]" {
		t.Fatalf("初始化文件应为 []，实际 %s", raw)
	}
}
