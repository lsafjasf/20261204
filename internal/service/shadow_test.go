package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"qcrouter/internal/domain"
	"qcrouter/internal/mock"
	"qcrouter/internal/samples"
	"qcrouter/internal/sim"
	"qcrouter/internal/store"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	dir := t.TempDir()
	engine, err := sim.New(mock.NewLocalProvider())
	if err != nil {
		t.Fatal(err)
	}
	strategyStore, err := store.NewStrategyStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	set := samples.Set{
		Source: "test://samples",
		Samples: []domain.Sample{
			{ID: "a1", Source: "test", Difficulty: "easy", TokensIn: 500, TokensOut: 200},
			{ID: "a2", Source: "test", Difficulty: "medium", TokensIn: 900, TokensOut: 400},
			{ID: "a3", Source: "test", Difficulty: "hard", TokensIn: 1500, TokensOut: 800},
		},
	}
	return New(engine, strategyStore, store.NewSnapshotStore(dir), store.NewShadowStore(dir), set)
}

func TestShadowDoesNotChangeProduction(t *testing.T) {
	svc := newTestService(t)
	baseline, err := svc.Strategies.Create("基线", "", domain.KindQuality,
		domain.Thresholds{MinPassRate: 0.5, MaxLatency: 2000, MaxCost: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Strategies.Promote(baseline.ID); err != nil {
		t.Fatal(err)
	}
	candidate, err := svc.Strategies.Create("候选", "", domain.KindCost,
		domain.Thresholds{MinPassRate: 0.5, MaxLatency: 2000, MaxCost: 1})
	if err != nil {
		t.Fatal(err)
	}

	result, err := svc.RunShadow(context.Background(), candidate.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.Promoted {
		t.Fatal("影子运行不能自动晋升策略")
	}
	active, ok := svc.Strategies.Active()
	if !ok || active.ID != baseline.ID {
		t.Fatal("影子运行不得改变生产流量所属策略")
	}
	if result.Provenance.MockSource == "" || result.Provenance.SampleSource != "test://samples" {
		t.Fatalf("影子结果必须包含完整来源：%+v", result.Provenance)
	}
	files, err := svc.Shadows.List()
	if err != nil || len(files) != 1 {
		t.Fatalf("影子结果应落盘为 JSON：%v %+v", err, files)
	}
	if _, err := os.Stat(filepath.Join(files[0].Path)); err != nil {
		t.Fatalf("影子 JSON 文件不存在：%v", err)
	}
}

func TestPromoteRequiresShadowAndSwapsProduction(t *testing.T) {
	svc := newTestService(t)
	baseline, _ := svc.Strategies.Create("基线", "", domain.KindQuality,
		domain.Thresholds{MinPassRate: 0.5, MaxLatency: 2000, MaxCost: 1})
	if _, err := svc.Strategies.Promote(baseline.ID); err != nil {
		t.Fatal(err)
	}
	candidate, _ := svc.Strategies.Create("候选", "", domain.KindLatency,
		domain.Thresholds{MinPassRate: 0.5, MaxLatency: 2000, MaxCost: 1})

	result, err := svc.Promote(context.Background(), candidate.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Promoted || result.PromotedAt == nil {
		t.Fatal("晋升结果应记录晋升标记与时间")
	}
	active, ok := svc.Strategies.Active()
	if !ok || active.ID != candidate.ID || active.Status != domain.StatusActive {
		t.Fatalf("晋升后候选策略应成为生产策略：%+v", active)
	}
	old, _ := svc.Strategies.Get(baseline.ID)
	if old.Status != domain.StatusArchived {
		t.Fatalf("旧生产策略应自动归档，得到 %s", old.Status)
	}
}

func TestRunShadowRejectsNonShadowStrategy(t *testing.T) {
	svc := newTestService(t)
	baseline, _ := svc.Strategies.Create("基线", "", domain.KindQuality,
		domain.Thresholds{MinPassRate: 0.5, MaxLatency: 2000, MaxCost: 1})
	if _, err := svc.Strategies.Promote(baseline.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunShadow(context.Background(), baseline.ID); err == nil {
		t.Fatal("生产策略不应允许再执行影子运行入口")
	}
}

func TestComparisonSnapshotContainsProvenance(t *testing.T) {
	svc := newTestService(t)
	shadow, _ := svc.Strategies.Create("唯一策略", "", domain.KindQuality,
		domain.Thresholds{MinPassRate: 0.5, MaxLatency: 2000, MaxCost: 1})
	snapshot, err := svc.RunComparison(context.Background(), "测试快照")
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Reports) != 1 || snapshot.Reports[0].Strategy.ID != shadow.ID {
		t.Fatalf("快照报告异常：%+v", snapshot.Reports)
	}
	if snapshot.Provenance.EngineVersion == "" || snapshot.Provenance.MockSource == "" {
		t.Fatalf("快照缺少来源信息：%+v", snapshot.Provenance)
	}
	files, err := svc.Snapshots.List()
	if err != nil || len(files) != 1 {
		t.Fatalf("模拟快照应落盘：%v %+v", err, files)
	}
}
