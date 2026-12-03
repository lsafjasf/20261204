package sim

import (
	"context"
	"reflect"
	"testing"

	"qcrouter/internal/domain"
	"qcrouter/internal/mock"
)

func testSamples() []domain.Sample {
	return []domain.Sample{
		{ID: "s1", Source: "test", Difficulty: "easy", TokensIn: 500, TokensOut: 200, MaxLatency: 600, MaxCost: 0.02},
		{ID: "s2", Source: "test", Difficulty: "medium", TokensIn: 1200, TokensOut: 600},
		{ID: "s3", Source: "test", Difficulty: "hard", TokensIn: 2000, TokensOut: 1000, MaxLatency: 1500, MaxCost: 0.08},
	}
}

func newTestEngine(t *testing.T) *Engine {
	t.Helper()
	engine, err := New(mock.NewLocalProvider())
	if err != nil {
		t.Fatal(err)
	}
	return engine
}

func TestSimulateStrategiesAreReproducible(t *testing.T) {
	engine := newTestEngine(t)
	samples := testSamples()
	strategy := domain.Strategy{
		ID: "st-1", Kind: domain.KindQuality, Status: domain.StatusShadow,
		Thresholds: domain.Thresholds{MinPassRate: 0.5, MaxLatency: 2000, MaxCost: 1},
	}
	first, decisions1, err := engine.Simulate(context.Background(), samples, strategy)
	if err != nil {
		t.Fatal(err)
	}
	second, decisions2, err := engine.Simulate(context.Background(), samples, strategy)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first.Metrics, second.Metrics) {
		t.Fatalf("重复模拟结果不一致：%+v vs %+v", first.Metrics, second.Metrics)
	}
	if len(decisions1) != len(decisions2) || len(decisions1) != len(samples) {
		t.Fatalf("决策数量异常：%d", len(decisions1))
	}
	if first.Metrics.Requests != len(samples) || first.Metrics.PassRate < 0 || first.Metrics.PassRate > 1 {
		t.Fatalf("聚合指标异常：%+v", first.Metrics)
	}
	if first.Metrics.P95LatencyMs <= 0 {
		t.Fatalf("P95 延迟应大于 0：%+v", first.Metrics)
	}
}

func TestStrictThresholdProducesNoEligible(t *testing.T) {
	engine := newTestEngine(t)
	strategy := domain.Strategy{
		ID: "st-strict", Kind: domain.KindCost,
		Thresholds: domain.Thresholds{MinPassRate: 0.999, MaxLatency: 1, MaxCost: 0.0001},
	}
	report, decisions, err := engine.Simulate(context.Background(), testSamples(), strategy)
	if err != nil {
		t.Fatal(err)
	}
	if report.Metrics.NoEligible != len(testSamples()) {
		t.Fatalf("严格阈值下全部样例应无合格模型，得到 %d", report.Metrics.NoEligible)
	}
	for _, decision := range decisions {
		if !decision.NoEligible || len(decision.Violations) == 0 {
			t.Fatalf("无合格模型时应记录违规维度：%+v", decision)
		}
	}
}

func TestCompareAllKinds(t *testing.T) {
	engine := newTestEngine(t)
	strategies := []domain.Strategy{
		{ID: "q", Kind: domain.KindQuality, Thresholds: domain.Thresholds{MinPassRate: 0.5, MaxLatency: 2000, MaxCost: 1}},
		{ID: "c", Kind: domain.KindCost, Thresholds: domain.Thresholds{MinPassRate: 0.5, MaxLatency: 2000, MaxCost: 1}},
		{ID: "l", Kind: domain.KindLatency, Thresholds: domain.Thresholds{MinPassRate: 0.5, MaxLatency: 2000, MaxCost: 1}},
	}
	reports, decisionMap, err := engine.Compare(context.Background(), testSamples(), strategies)
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) != 3 || len(decisionMap) != 3 {
		t.Fatalf("应返回 3 份策略报告，得到 %d", len(reports))
	}
}

func TestPreviewThresholdFlagsImpacted(t *testing.T) {
	engine := newTestEngine(t)
	current := domain.Thresholds{MinPassRate: 0.5, MaxLatency: 2000, MaxCost: 1}
	strict := domain.Thresholds{MinPassRate: 0.999, MaxLatency: 1, MaxCost: 0.0001}
	summary, err := engine.PreviewThreshold(context.Background(), testSamples(), current, strict)
	if err != nil {
		t.Fatal(err)
	}
	if summary.TotalSamples != len(testSamples()) || summary.ImpactedCount == 0 {
		t.Fatalf("严格应收紧所有样例：%+v", summary)
	}
	if summary.NoEligibleCount != len(testSamples()) {
		t.Fatalf("所有样例都应无合格模型，得到 %d", summary.NoEligibleCount)
	}
}
