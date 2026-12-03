package store

import (
	"errors"
	"testing"

	"qcrouter/internal/domain"
)

func TestStrategyLifecycle(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStrategyStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	thresholds := domain.Thresholds{MinPassRate: 0.9, MaxLatency: 500, MaxCost: 0.02}
	shadow, err := s.Create("影子策略", "", domain.KindCost, thresholds)
	if err != nil {
		t.Fatal(err)
	}
	if shadow.Status != domain.StatusShadow {
		t.Fatalf("新策略必须是影子状态，得到 %s", shadow.Status)
	}

	updated, err := s.UpdateThresholds(shadow.ID, domain.Thresholds{MinPassRate: 0.8, MaxLatency: 700, MaxCost: 0.03}, "收紧费用")
	if err != nil {
		t.Fatal(err)
	}
	if updated.Revision != 2 {
		t.Fatalf("阈值更新后修订号应为 2，得到 %d", updated.Revision)
	}

	promoted, err := s.Promote(shadow.ID)
	if err != nil {
		t.Fatal(err)
	}
	if promoted.Status != domain.StatusActive {
		t.Fatalf("晋升后应为生产状态，得到 %s", promoted.Status)
	}
	active, ok := s.Active()
	if !ok || active.ID != shadow.ID {
		t.Fatalf("生产策略查询错误：%+v", active)
	}
	if _, err := s.UpdateThresholds(shadow.ID, thresholds, ""); err == nil {
		t.Fatal("生产策略的阈值必须锁定")
	}

	second, _ := s.Create("第二条影子", "", domain.KindLatency, thresholds)
	if _, err := s.Archive(shadow.ID); err == nil {
		t.Fatal("生产策略不能直接归档")
	}
	if _, err := s.Promote(second.ID); err != nil {
		t.Fatal(err)
	}
	archived, err := s.Archive(shadow.ID)
	if err != nil {
		t.Fatal(err)
	}
	if archived.Status != domain.StatusArchived {
		t.Fatalf("旧生产策略应被归档，得到 %s", archived.Status)
	}

	reloaded, err := NewStrategyStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.List()) != 2 {
		t.Fatalf("持久化后应保留 2 条策略，得到 %d", len(reloaded.List()))
	}
	if _, err := reloaded.Get("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("缺失策略应返回 ErrNotFound，得到 %v", err)
	}
}

func TestSnapshotAndShadowFiles(t *testing.T) {
	dir := t.TempDir()
	snapshots := NewSnapshotStore(dir)
	shadows := NewShadowStore(dir)

	snapshot := &domain.Snapshot{ID: "100", CreatedAt: snapshotTime()}
	path, err := snapshots.Save(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if path == "" {
		t.Fatal("快照应返回文件路径")
	}
	files, err := snapshots.List()
	if err != nil || len(files) != 1 || files[0].ID != "100" {
		t.Fatalf("快照列表错误：%v %+v", err, files)
	}

	result := &domain.ShadowResult{ID: "200", StrategyID: "st-1"}
	if _, err := shadows.Save(result); err != nil {
		t.Fatal(err)
	}
	shadowFiles, err := shadows.List()
	if err != nil || len(shadowFiles) != 1 || shadowFiles[0].ID != "200" {
		t.Fatalf("影子文件列表错误：%v %+v", err, shadowFiles)
	}
}
