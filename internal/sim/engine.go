package sim

import (
	"context"
	"math"
	"sort"

	"qcrouter/internal/domain"
	"qcrouter/internal/mock"
)

// EngineVersion 标记模拟引擎版本，写入快照来源信息。
const EngineVersion = "sim-engine/1"

// Engine 基于本地 mock 对历史样例做策略回放。
type Engine struct {
	provider mock.Provider
	models   []domain.ModelInfo
}

func New(provider mock.Provider) (*Engine, error) {
	models, err := provider.Models(context.Background())
	if err != nil {
		return nil, err
	}
	return &Engine{provider: provider, models: models}, nil
}

func (e *Engine) ProviderSource() string { return e.provider.Source() }

// ModelsForView 返回模型目录副本，供页面展示 mock 的通过率与定价。
func (e *Engine) ModelsForView() []domain.ModelInfo {
	out := make([]domain.ModelInfo, len(e.models))
	copy(out, e.models)
	return out
}

// evaluateAll 对单条样例评估全部候选模型。
func (e *Engine) evaluateAll(ctx context.Context, sample domain.Sample) ([]domain.EvaluateResult, error) {
	results := make([]domain.EvaluateResult, 0, len(e.models))
	for _, model := range e.models {
		res, err := e.provider.Evaluate(ctx, model, sample)
		if err != nil {
			return nil, err
		}
		results = append(results, res)
	}
	return results, nil
}

func eligible(res domain.EvaluateResult, sample domain.Sample, t domain.Thresholds) []string {
	var violations []string
	if res.PassRate < t.MinPassRate {
		violations = append(violations, "minPassRate")
	}
	if res.LatencyMs > t.MaxLatency {
		violations = append(violations, "maxLatencyMs")
	}
	if res.CostUsd > t.MaxCost {
		violations = append(violations, "maxCostUsd")
	}
	if sample.MaxLatency > 0 && res.LatencyMs > sample.MaxLatency {
		violations = append(violations, "sampleMaxLatencyMs")
	}
	if sample.MaxCost > 0 && res.CostUsd > sample.MaxCost {
		violations = append(violations, "sampleMaxCostUsd")
	}
	return violations
}

func selectByKind(kind domain.StrategyKind, pool []domain.EvaluateResult) domain.EvaluateResult {
	sort.SliceStable(pool, func(i, j int) bool {
		switch kind {
		case domain.KindQuality:
			if pool[i].PassRate != pool[j].PassRate {
				return pool[i].PassRate > pool[j].PassRate
			}
			return pool[i].LatencyMs < pool[j].LatencyMs
		case domain.KindCost:
			if pool[i].CostUsd != pool[j].CostUsd {
				return pool[i].CostUsd < pool[j].CostUsd
			}
			return pool[i].PassRate > pool[j].PassRate
		default: // latency
			if pool[i].LatencyMs != pool[j].LatencyMs {
				return pool[i].LatencyMs < pool[j].LatencyMs
			}
			return pool[i].PassRate > pool[j].PassRate
		}
	})
	return pool[0]
}

// Route 对单条样例执行一次完整路由决策。
func (e *Engine) Route(ctx context.Context, sample domain.Sample, strategy domain.Strategy) (domain.Decision, error) {
	results, err := e.evaluateAll(ctx, sample)
	if err != nil {
		return domain.Decision{}, err
	}
	decision := domain.Decision{
		SampleID:   sample.ID,
		AllResults: results,
		Thresholds: strategy.Thresholds,
	}

	pool := make([]domain.EvaluateResult, 0, len(results))
	seenViolations := map[string]bool{}
	for _, res := range results {
		violations := eligible(res, sample, strategy.Thresholds)
		if len(violations) == 0 {
			pool = append(pool, res)
			continue
		}
		for _, v := range violations {
			seenViolations[v] = true
		}
	}
	decision.EligibleCount = len(pool)
	if len(pool) == 0 {
		decision.NoEligible = true
		for v := range seenViolations {
			decision.Violations = append(decision.Violations, v)
		}
		sort.Strings(decision.Violations)
		return decision, nil
	}

	chosen := selectByKind(strategy.Kind, pool)
	decision.SelectedModel = chosen.ModelID
	decision.Passed = chosen.Passed
	decision.LatencyMs = chosen.LatencyMs
	decision.CostUsd = chosen.CostUsd
	return decision, nil
}

// Simulate 对整组样例回放单条策略并聚合指标。
func (e *Engine) Simulate(ctx context.Context, samples []domain.Sample, strategy domain.Strategy) (domain.StrategyReport, []domain.Decision, error) {
	decisions := make([]domain.Decision, 0, len(samples))
	metrics := domain.Metrics{Requests: len(samples), ModelUsage: map[string]int{}}
	latencies := make([]int64, 0, len(samples))

	for _, sample := range samples {
		decision, err := e.Route(ctx, sample, strategy)
		if err != nil {
			return domain.StrategyReport{}, nil, err
		}
		decisions = append(decisions, decision)
		if decision.NoEligible {
			metrics.NoEligible++
			continue
		}
		if decision.Passed {
			metrics.Passed++
		}
		latencies = append(latencies, decision.LatencyMs)
		metrics.TotalCostUsd += decision.CostUsd
		metrics.ModelUsage[decision.SelectedModel]++
	}

	routed := len(latencies)
	if metrics.Requests > 0 {
		metrics.PassRate = round4(float64(metrics.Passed) / float64(metrics.Requests))
	}
	if routed > 0 {
		metrics.AvgLatencyMs = round4(float64(sum(latencies)) / float64(routed))
		metrics.P95LatencyMs = percentile95(latencies)
		metrics.AvgCostUsd = round4(metrics.TotalCostUsd / float64(routed))
		metrics.TotalCostUsd = round4(metrics.TotalCostUsd)
	}
	return domain.StrategyReport{Strategy: strategy, Metrics: metrics}, decisions, nil
}

// Compare 并行概念上对比多条策略（顺序回放，结果互不影响）。
func (e *Engine) Compare(ctx context.Context, samples []domain.Sample, strategies []domain.Strategy) ([]domain.StrategyReport, map[string][]domain.Decision, error) {
	reports := make([]domain.StrategyReport, 0, len(strategies))
	decisionMap := map[string][]domain.Decision{}
	for _, strategy := range strategies {
		report, decisions, err := e.Simulate(ctx, samples, strategy)
		if err != nil {
			return nil, nil, err
		}
		reports = append(reports, report)
		decisionMap[strategy.ID] = decisions
	}
	return reports, decisionMap, nil
}

func sum(values []int64) int64 {
	var total int64
	for _, v := range values {
		total += v
	}
	return total
}

func percentile95(values []int64) int64 {
	sorted := append([]int64(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	idx := int(math.Ceil(0.95*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	return sorted[idx]
}

func round4(v float64) float64 {
	return float64(int64(v*10000+0.5)) / 10000
}
