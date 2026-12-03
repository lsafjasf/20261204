package sim

import (
	"context"
	"sort"

	"qcrouter/internal/domain"
)

// ModelViolation 描述某模型在提议阈值下未通过的维度。
type ModelViolation struct {
	ModelID    string   `json:"modelId"`
	Violations []string `json:"violations"`
}

// ImpactedSample 是阈值预览中受影响的单条样例。
type ImpactedSample struct {
	Sample           domain.Sample    `json:"sample"`
	CurrentEligible  int              `json:"currentEligible"`
	ProposedEligible int              `json:"proposedEligible"`
	NoEligible       bool             `json:"noEligible"`
	ModelViolations  []ModelViolation `json:"modelViolations"`
	Reasons          []string         `json:"reasons"`
}

// PreviewSummary 汇总预览结果。
type PreviewSummary struct {
	TotalSamples    int               `json:"totalSamples"`
	ImpactedCount   int               `json:"impactedCount"`
	NoEligibleCount int               `json:"noEligibleCount"`
	Current         domain.Thresholds `json:"current"`
	Proposed        domain.Thresholds `json:"proposed"`
	Impacted        []ImpactedSample  `json:"impacted"`
}

// PreviewThreshold 对比当前与提议阈值，预览受影响请求，不写入任何策略。
func (e *Engine) PreviewThreshold(ctx context.Context, samples []domain.Sample, current, proposed domain.Thresholds) (PreviewSummary, error) {
	summary := PreviewSummary{
		TotalSamples: len(samples),
		Current:      current,
		Proposed:     proposed,
	}
	for _, sample := range samples {
		results, err := e.evaluateAll(ctx, sample)
		if err != nil {
			return PreviewSummary{}, err
		}
		currentEligible, proposedEligible := 0, 0
		var modelViolations []ModelViolation
		reasons := map[string]bool{}
		for _, res := range results {
			if len(eligible(res, sample, current)) == 0 {
				currentEligible++
			}
			violations := eligible(res, sample, proposed)
			if len(violations) == 0 {
				proposedEligible++
				continue
			}
			modelViolations = append(modelViolations, ModelViolation{ModelID: res.ModelID, Violations: violations})
			for _, v := range violations {
				reasons[v] = true
			}
		}
		if currentEligible == proposedEligible && proposedEligible > 0 && len(modelViolations) == 0 {
			continue
		}
		entry := ImpactedSample{
			Sample:           sample,
			CurrentEligible:  currentEligible,
			ProposedEligible: proposedEligible,
			NoEligible:       proposedEligible == 0,
			ModelViolations:  modelViolations,
		}
		for reason := range reasons {
			entry.Reasons = append(entry.Reasons, reason)
		}
		sort.Strings(entry.Reasons)
		summary.Impacted = append(summary.Impacted, entry)
		if entry.NoEligible {
			summary.NoEligibleCount++
		}
	}
	summary.ImpactedCount = len(summary.Impacted)
	return summary, nil
}
