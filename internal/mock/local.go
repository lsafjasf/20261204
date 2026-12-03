package mock

import (
	"context"
	"hash/fnv"

	"qcrouter/internal/domain"
)

// LocalProvider 是确定性的本地 mock：同样的模型+样例永远产出同样结果，
// 不依赖外部网络，便于历史回放与快照复现。
type LocalProvider struct {
	models []domain.ModelInfo
}

// NewLocalProvider 构造内置模型目录的本地 mock。
func NewLocalProvider() *LocalProvider {
	return &LocalProvider{models: DefaultModels()}
}

// DefaultModels 返回内置的四个候选模型，通过率与定价均为 mock 数据。
func DefaultModels() []domain.ModelInfo {
	return []domain.ModelInfo{
		{ID: "model-alpha", Name: "Alpha Pro", Vendor: "mock-vendor", BasePassRate: 0.955, BaseLatencyMs: 820, PriceInPerM: 3.0, PriceOutPerM: 12.0},
		{ID: "model-beta", Name: "Beta Standard", Vendor: "mock-vendor", BasePassRate: 0.91, BaseLatencyMs: 520, PriceInPerM: 1.5, PriceOutPerM: 6.0},
		{ID: "model-gamma", Name: "Gamma Lite", Vendor: "mock-vendor", BasePassRate: 0.84, BaseLatencyMs: 260, PriceInPerM: 0.5, PriceOutPerM: 2.0},
		{ID: "model-delta", Name: "Delta Turbo", Vendor: "mock-vendor", BasePassRate: 0.88, BaseLatencyMs: 180, PriceInPerM: 0.8, PriceOutPerM: 3.2},
	}
}

func (p *LocalProvider) Models(_ context.Context) ([]domain.ModelInfo, error) {
	out := make([]domain.ModelInfo, len(p.models))
	copy(out, p.models)
	return out, nil
}

func (p *LocalProvider) Source() string { return "local-mock://in-process" }

// hashUnit 返回 0..1 的确定性哈希值。
func hashUnit(parts ...string) float64 {
	h := fnv.New64a()
	for _, part := range parts {
		h.Write([]byte(part))
		h.Write([]byte("|"))
	}
	return float64(h.Sum64()%1_000_000) / 1_000_000
}

func (p *LocalProvider) Evaluate(_ context.Context, model domain.ModelInfo, sample domain.Sample) (domain.EvaluateResult, error) {
	rate := clamp01(model.BasePassRate * passFactor(sample.Difficulty))
	roll := hashUnit("pass", model.ID, sample.ID)
	passed := roll < rate

	jitter := 0.85 + hashUnit("lat", model.ID, sample.ID)*0.3
	latency := int64(float64(model.BaseLatencyMs) * latencyFactor(sample.Difficulty) * jitter)

	cost := float64(sample.TokensIn)/1_000_000*model.PriceInPerM +
		float64(sample.TokensOut)/1_000_000*model.PriceOutPerM

	return domain.EvaluateResult{
		ModelID:    model.ID,
		SampleID:   sample.ID,
		Passed:     passed,
		PassRate:   rate,
		LatencyMs:  latency,
		CostUsd:    round4(cost),
		MockSource: p.Source(),
	}, nil
}

func round4(v float64) float64 {
	return float64(int64(v*10000+0.5)) / 10000
}
