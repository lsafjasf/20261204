package mock

import (
	"context"

	"qcrouter/internal/domain"
)

// Provider 抽象模型通过率与费用数据源。生产环境可替换为真实供应商，
// 当前实现全部接入本地 mock（进程内或本地 HTTP）。
type Provider interface {
	Models(ctx context.Context) ([]domain.ModelInfo, error)
	Evaluate(ctx context.Context, model domain.ModelInfo, sample domain.Sample) (domain.EvaluateResult, error)
	Source() string
}

var difficultyPassFactor = map[string]float64{
	"easy":   1.08,
	"medium": 1.0,
	"hard":   0.82,
}

var difficultyLatencyFactor = map[string]float64{
	"easy":   0.8,
	"medium": 1.0,
	"hard":   1.35,
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func passFactor(difficulty string) float64 {
	if f, ok := difficultyPassFactor[difficulty]; ok {
		return f
	}
	return 1
}

func latencyFactor(difficulty string) float64 {
	if f, ok := difficultyLatencyFactor[difficulty]; ok {
		return f
	}
	return 1
}
