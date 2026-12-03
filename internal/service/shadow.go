package service

import (
	"context"
	"fmt"
	"time"

	"qcrouter/internal/domain"
)

// RunShadow 对影子策略做影子运行：只计算并落盘结果，不改变生产流量。
func (s *Service) RunShadow(ctx context.Context, strategyID string) (*domain.ShadowResult, error) {
	strategy, err := s.Strategies.Get(strategyID)
	if err != nil {
		return nil, err
	}
	if strategy.Status != domain.StatusShadow {
		return nil, fmt.Errorf("策略 %s 不是影子状态（当前 %s），仅影子策略可执行影子运行", strategyID, strategy.Status)
	}

	shadowReport, _, err := s.Engine.Simulate(ctx, s.SampleSet.Samples, strategy)
	if err != nil {
		return nil, err
	}
	result := &domain.ShadowResult{
		ID:           fmt.Sprintf("%d", time.Now().UTC().UnixNano()),
		StrategyID:   strategy.ID,
		StrategyRev:  strategy.Revision,
		Status:       strategy.Status,
		CreatedAt:    time.Now().UTC(),
		Provenance:   s.provenance(strategy),
		ShadowReport: shadowReport,
	}

	if active, ok := s.Strategies.Active(); ok {
		activeReport, _, err := s.Engine.Simulate(ctx, s.SampleSet.Samples, active)
		if err != nil {
			return nil, err
		}
		result.ActiveReport = &activeReport
		result.PromotionHint = buildHint(shadowReport.Metrics, activeReport.Metrics)
	} else {
		result.PromotionHint = "当前没有生产策略，影子运行通过后可晋升为首个生产策略"
	}

	if _, err := s.Shadows.Save(result); err != nil {
		return nil, err
	}
	return result, nil
}

// Promote 晋升前要求至少有一次影子运行记录，且策略仍是影子状态。
func (s *Service) Promote(ctx context.Context, strategyID string) (*domain.ShadowResult, error) {
	strategy, err := s.Strategies.Get(strategyID)
	if err != nil {
		return nil, err
	}
	if strategy.Status != domain.StatusShadow {
		return nil, fmt.Errorf("只有影子策略可以晋升，当前状态 %s", strategy.Status)
	}
	result, err := s.RunShadow(ctx, strategyID)
	if err != nil {
		return nil, err
	}
	promoted, err := s.Strategies.Promote(strategyID)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	result.Promoted = true
	result.PromotedAt = &now
	result.Status = promoted.Status
	if _, err := s.Shadows.Save(result); err != nil {
		return nil, err
	}
	return result, nil
}

func buildHint(shadow, active domain.Metrics) string {
	switch {
	case shadow.PassRate < active.PassRate:
		return fmt.Sprintf("不建议晋升：影子通过率 %.4f 低于生产 %.4f", shadow.PassRate, active.PassRate)
	case shadow.TotalCostUsd > active.TotalCostUsd && shadow.PassRate <= active.PassRate:
		return fmt.Sprintf("不建议晋升：费用 %.4f 高于生产 %.4f 且通过率无提升", shadow.TotalCostUsd, active.TotalCostUsd)
	case shadow.AvgLatencyMs > active.AvgLatencyMs && shadow.PassRate <= active.PassRate:
		return fmt.Sprintf("谨慎晋升：平均延迟 %.1fms 高于生产 %.1fms", shadow.AvgLatencyMs, active.AvgLatencyMs)
	default:
		return fmt.Sprintf("可考虑晋升：通过率 %.4f（生产 %.4f），费用 %.4f（生产 %.4f）", shadow.PassRate, active.PassRate, shadow.TotalCostUsd, active.TotalCostUsd)
	}
}
