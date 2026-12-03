package store

import (
	"path/filepath"
	"testing"
	"time"

	"escsearch/internal/strategy"
)

func TestSaveLoadList(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	fileStore, err := NewFileStore(dir)
	if err != nil {
		t.Fatalf("创建存储失败: %v", err)
	}

	session := strategy.Session{
		ID:          "sess-json-1",
		Query:       "账单异常上涨",
		Status:      strategy.StatusSucceeded,
		BudgetTotal: 10,
		BudgetUsed:  1,
		BudgetLeft:  9,
		Decisions: []strategy.Decision{{
			Level:       0,
			LevelName:   "基础召回",
			Confidence:  0.8,
			BudgetAfter: 9,
			Reason:      "首次检索即达标",
			NewEvidence: []strategy.Evidence{{DocID: "doc-009", Title: "云主机账单异常上涨排查"}},
			At:          time.Now(),
		}},
		SeenDocs:  map[string]bool{"doc-009": true},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	if err := fileStore.Save(session); err != nil {
		t.Fatalf("保存失败: %v", err)
	}

	loaded, err := fileStore.Load(session.ID)
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if loaded.Query != session.Query || loaded.Status != session.Status {
		t.Fatalf("读取内容不一致: %+v", loaded)
	}
	if len(loaded.Decisions) != 1 || loaded.Decisions[0].NewEvidence[0].DocID != "doc-009" {
		t.Fatalf("决策与证据未正确持久化: %+v", loaded.Decisions)
	}

	list, err := fileStore.List()
	if err != nil || len(list) != 1 {
		t.Fatalf("List 结果异常: %d err=%v", len(list), err)
	}
}

func TestLoadMissingReturnsError(t *testing.T) {
	fileStore, _ := NewFileStore(t.TempDir())
	if _, err := fileStore.Load("not-exist"); err == nil {
		t.Fatal("读取不存在的会话应返回错误")
	}
}
