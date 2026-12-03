package experiment

import (
	"fmt"
	"math"
)

type VariantMetrics struct {
	Variant          string          `json:"variant"`
	Config           RetrievalConfig `json:"config"`
	Samples          int             `json:"samples"`
	EvidenceCoverage float64         `json:"evidence_coverage"`
	QualityScore     float64         `json:"quality_score"`
	CostUSD          float64         `json:"cost_usd"`
	LatencyMS        float64         `json:"latency_ms"`
}

type Comparison struct {
	Metric        string     `json:"metric"`
	BetterVariant string     `json:"better_variant,omitempty"`
	MeanDiff      float64    `json:"mean_diff"`
	CI95          [2]float64 `json:"ci95"`
	Significant   bool       `json:"significant"`
}

type VersionReport struct {
	VersionID    string                    `json:"version_id"`
	SampleTarget int                       `json:"sample_target_per_variant"`
	Decision     string                    `json:"decision"`
	Message      string                    `json:"message"`
	Variants     map[string]VariantMetrics `json:"variants"`
	Quality      Comparison                `json:"quality_comparison"`
	Cost         Comparison                `json:"cost_comparison"`
	Coverage     Comparison                `json:"coverage_comparison"`
}

type aggregate struct {
	coverageSum  float64
	qualitySum   float64
	costSum      float64
	latencySum   float64
	qualityVals  []float64
	costVals     []float64
	coverageVals []float64
}

func buildReport(version ExperimentVersion, results []Result) VersionReport {
	aggregates := map[string]*aggregate{
		VariantA: {},
		VariantB: {},
	}
	for _, result := range results {
		if result.VersionID != version.ID {
			continue
		}
		a, ok := aggregates[result.Variant]
		if !ok {
			continue
		}
		a.coverageSum += result.Evidence.Coverage
		a.qualitySum += result.Quality.Score
		a.costSum += result.Cost.USD
		a.latencySum += float64(result.Cost.LatencyMS)
		a.coverageVals = append(a.coverageVals, result.Evidence.Coverage)
		a.qualityVals = append(a.qualityVals, result.Quality.Score)
		a.costVals = append(a.costVals, result.Cost.USD)
	}

	report := VersionReport{
		VersionID:    version.ID,
		SampleTarget: MinSamplesPerVariant,
		Variants:     make(map[string]VariantMetrics, 2),
	}
	for _, variant := range []string{VariantA, VariantB} {
		a := aggregates[variant]
		n := len(a.qualityVals)
		metrics := VariantMetrics{
			Variant: variant,
			Config:  version.Configs[variant],
			Samples: n,
		}
		if n > 0 {
			metrics.EvidenceCoverage = a.coverageSum / float64(n)
			metrics.QualityScore = a.qualitySum / float64(n)
			metrics.CostUSD = a.costSum / float64(n)
			metrics.LatencyMS = a.latencySum / float64(n)
		}
		report.Variants[variant] = metrics
	}

	report.Coverage = compareSamples(
		"evidence_coverage",
		aggregates[VariantA].coverageVals,
		aggregates[VariantB].coverageVals,
		true,
	)
	report.Quality = compareSamples(
		"quality",
		aggregates[VariantA].qualityVals,
		aggregates[VariantB].qualityVals,
		true,
	)
	report.Cost = compareSamples(
		"cost",
		aggregates[VariantA].costVals,
		aggregates[VariantB].costVals,
		false,
	)

	na := report.Variants[VariantA].Samples
	nb := report.Variants[VariantB].Samples
	if na < MinSamplesPerVariant || nb < MinSamplesPerVariant {
		report.Decision = "insufficient_samples"
		report.Message = fmt.Sprintf(
			"样本不足：A 有 %d 条、B 有 %d 条；每组至少需要 %d 条，暂不判定优劣。",
			na, nb, MinSamplesPerVariant,
		)
		return report
	}

	if report.Quality.Significant {
		report.Decision = "quality_winner"
		report.Message = fmt.Sprintf(
			"回答质量差异达到 95%% 显著水平，%s 更优；证据覆盖与成本见下方对照。",
			report.Quality.BetterVariant,
		)
		return report
	}
	if report.Cost.Significant {
		report.Decision = "cost_advantage"
		report.Message = fmt.Sprintf(
			"回答质量差异未达显著水平；%s 的平均成本显著更低，仅判定其成本占优。",
			report.Cost.BetterVariant,
		)
		return report
	}

	report.Decision = "no_clear_winner"
	report.Message = "样本已达标，但回答质量与成本差异均未达 95% 显著水平，暂不判定优劣。"
	return report
}

func compareSamples(metric string, a, b []float64, higherIsBetter bool) Comparison {
	result := Comparison{Metric: metric}
	if len(a) == 0 || len(b) == 0 {
		return result
	}
	meanA := mean(a)
	meanB := mean(b)
	result.MeanDiff = meanA - meanB

	varianceA := sampleVariance(a, meanA)
	varianceB := sampleVariance(b, meanB)
	standardError := math.Sqrt(varianceA/float64(len(a)) + varianceB/float64(len(b)))
	margin := 1.96 * standardError
	result.CI95 = [2]float64{result.MeanDiff - margin, result.MeanDiff + margin}
	if len(a) < MinSamplesPerVariant || len(b) < MinSamplesPerVariant {
		return result
	}

	if margin == 0 {
		result.Significant = result.MeanDiff != 0
	} else if higherIsBetter {
		result.Significant = result.CI95[0] > 0 || result.CI95[1] < 0
	} else {
		result.Significant = result.CI95[0] > 0 || result.CI95[1] < 0
	}
	if result.Significant {
		if higherIsBetter {
			if meanA > meanB {
				result.BetterVariant = VariantA
			} else {
				result.BetterVariant = VariantB
			}
		} else if meanA < meanB {
			result.BetterVariant = VariantA
		} else {
			result.BetterVariant = VariantB
		}
	}
	return result
}

func mean(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	var sum float64
	for _, value := range values {
		sum += value
	}
	return sum / float64(len(values))
}

func sampleVariance(values []float64, avg float64) float64 {
	if len(values) < 2 {
		return 0
	}
	var sum float64
	for _, value := range values {
		delta := value - avg
		sum += delta * delta
	}
	return sum / float64(len(values)-1)
}
