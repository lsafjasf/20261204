package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestJSONFileAppendUpdateList(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recs.json")
	store := NewJSONFile[ReconciliationRecord](path)

	if _, err := store.List(); err != nil {
		t.Fatalf("空存储 List 不应报错: %v", err)
	}

	now := time.Now()
	rec := ReconciliationRecord{ID: "r1", State: ReconcilePending, CreatedAt: now}
	if err := store.Append(rec); err != nil {
		t.Fatal(err)
	}
	rec.State = ReconcileResolved
	rec.Note = "已对账"
	if err := store.Update(rec.ID, rec, func(r ReconciliationRecord) string { return r.ID }); err != nil {
		t.Fatal(err)
	}

	got, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].State != ReconcileResolved {
		t.Fatalf("更新未生效: %+v", got)
	}

	if err := store.Update("missing", rec, func(r ReconciliationRecord) string { return r.ID }); err != ErrNotFound {
		t.Fatalf("更新不存在的记录应返回 ErrNotFound, 实际 %v", err)
	}
}

func TestCallAndReconciliationStores(t *testing.T) {
	dir := t.TempDir()
	calls := NewCallStore(filepath.Join(dir, "calls.json"))
	recs := NewReconciliationStore(filepath.Join(dir, "recs.json"))

	if err := calls.Append(IrreversibleCallRecord{ID: "c1", Status: CallInFlight}); err != nil {
		t.Fatal(err)
	}
	if err := recs.Append(ReconciliationRecord{ID: "r1", State: ReconcilePending}); err != nil {
		t.Fatal(err)
	}

	list, err := calls.List()
	if err != nil || len(list) != 1 || list[0].ID != "c1" {
		t.Fatalf("调用存储异常: %v %v", list, err)
	}
	rlist, err := recs.List()
	if err != nil || len(rlist) != 1 || rlist[0].State != ReconcilePending {
		t.Fatalf("对账存储异常: %v %v", rlist, err)
	}
}
