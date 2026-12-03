package experiment

import (
	"testing"
	"time"
)

func TestReportWaitsForMinimumSamples(t *testing.T) {
	version := defaultVersion(time.Now())
	results := append(
		syntheticResults(version.ID, VariantA, 29, 0.9, 0.001),
		syntheticResults(version.ID, VariantB, 29, 0.4, 0.002)...,
	)
	report := buildReport(version, results)
	if report.Decision != "insufficient_samples" {
		t.Fatalf("expected insufficient_samples, got %s", report.Decision)
	}
	if report.Quality.Significant {
		t.Fatal("quality was marked significant before both groups reached the sample target")
	}
}

func TestReportOnlyDeclaresWinnerWithEnoughSamples(t *testing.T) {
	version := defaultVersion(time.Now())
	results := append(
		syntheticResults(version.ID, VariantA, 30, 0.9, 0.001),
		syntheticResults(version.ID, VariantB, 30, 0.5, 0.002)...,
	)
	report := buildReport(version, results)
	if report.Decision != "quality_winner" {
		t.Fatalf("expected quality_winner, got %s", report.Decision)
	}
	if report.Quality.BetterVariant != VariantA {
		t.Fatalf("expected A to win quality, got %s", report.Quality.BetterVariant)
	}
}

func TestReportAvoidsWinnerWhenDifferencesAreNotSignificant(t *testing.T) {
	version := defaultVersion(time.Now())
	results := append(
		syntheticResults(version.ID, VariantA, 30, 0.8, 0.001),
		syntheticResults(version.ID, VariantB, 30, 0.8, 0.001)...,
	)
	report := buildReport(version, results)
	if report.Decision != "no_clear_winner" {
		t.Fatalf("expected no_clear_winner, got %s", report.Decision)
	}
}

func syntheticResults(versionID, variant string, count int, quality, cost float64) []Result {
	results := make([]Result, 0, count)
	for i := 0; i < count; i++ {
		results = append(results, Result{
			ID:        variant + "-" + itoa(i),
			VersionID: versionID,
			Variant:   variant,
			Evidence:  EvidenceSample{Coverage: quality},
			Quality:   QualitySample{Score: quality},
			Cost:      CostSample{USD: cost, LatencyMS: 100},
		})
	}
	return results
}
