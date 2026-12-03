package replay

import (
	"encoding/json"
	"fmt"

	"normgate/internal/canonical"
	"normgate/internal/normalize"
	"normgate/internal/samples"
)

// CaseResult is the replay outcome for one sample.
type CaseResult struct {
	ID        string   `json:"id"`
	Provider  string   `json:"provider"`
	Passed    bool     `json:"passed"`
	Failures  []string `json:"failures,omitempty"`
	Blocked   bool     `json:"blocked"`
	Summaries []string `json:"anomaly_summaries,omitempty"`
}

// Report summarizes a full replay run.
type Report struct {
	ManifestVersion string       `json:"manifest_version"`
	Total           int          `json:"total"`
	Passed          int          `json:"passed"`
	Failed          int          `json:"failed"`
	Cases           []CaseResult `json:"cases"`
}

// Run replays every fixed sample through the currently registered adapters
// and validates the manifest expectations.
func Run(manifest *samples.Manifest) *Report {
	report := &Report{ManifestVersion: manifest.Version}
	for _, sample := range manifest.Samples {
		report.Total++
		caseResult := runCase(sample)
		if caseResult.Passed {
			report.Passed++
		} else {
			report.Failed++
		}
		report.Cases = append(report.Cases, caseResult)
	}
	return report
}

func runCase(sample samples.Sample) CaseResult {
	caseResult := CaseResult{ID: sample.ID, Provider: sample.Provider}
	adapter, err := normalize.Get(sample.Provider)
	if err != nil {
		caseResult.Failures = append(caseResult.Failures, err.Error())
		return caseResult
	}

	result, err := adapter.Normalize(sample.Payload)
	if err != nil {
		caseResult.Blocked = true
		if sample.Expect.OK {
			caseResult.Failures = append(caseResult.Failures, "expected successful normalization, got error: "+err.Error())
		}
		if !sample.Expect.Blocked {
			caseResult.Failures = append(caseResult.Failures, "expected payload to reach business layer, but normalization failed")
		}
		caseResult.Passed = len(caseResult.Failures) == 0
		return caseResult
	}

	caseResult.Blocked = result.Response.HasAnomalies()
	caseResult.Summaries = result.Response.Anomalies
	resp := result.Response

	if sample.Expect.OK && resp.HasAnomalies() {
		caseResult.Failures = append(caseResult.Failures, "expected clean normalization, got anomalies")
	}
	if !sample.Expect.OK && !resp.HasAnomalies() {
		caseResult.Failures = append(caseResult.Failures, "expected anomalies, but response was clean")
	}
	if sample.Expect.Blocked != caseResult.Blocked {
		caseResult.Failures = append(caseResult.Failures,
			fmt.Sprintf("blocked = %v, want %v", caseResult.Blocked, sample.Expect.Blocked))
	}
	if sample.Expect.FinishReason != "" && sample.Expect.FinishReason != resp.FinishReason {
		caseResult.Failures = append(caseResult.Failures,
			fmt.Sprintf("finish_reason = %q, want %q", resp.FinishReason, sample.Expect.FinishReason))
	}
	if sample.Expect.ToolCalls != countToolCalls(resp) {
		caseResult.Failures = append(caseResult.Failures,
			fmt.Sprintf("tool_calls = %d, want %d", countToolCalls(resp), sample.Expect.ToolCalls))
	}
	if sample.Expect.Citations != countCitations(resp) {
		caseResult.Failures = append(caseResult.Failures,
			fmt.Sprintf("citations = %d, want %d", countCitations(resp), sample.Expect.Citations))
	}
	if sample.Expect.ErrorCode != "" {
		if resp.Error == nil {
			caseResult.Failures = append(caseResult.Failures, "expected normalized error, got none")
		} else if resp.Error.Code != sample.Expect.ErrorCode {
			caseResult.Failures = append(caseResult.Failures,
				fmt.Sprintf("error_code = %q, want %q", resp.Error.Code, sample.Expect.ErrorCode))
		}
	}
	for _, wantedField := range sample.Expect.AnomalyFields {
		if !hasAnomalyField(result.Anomalies, wantedField) {
			caseResult.Failures = append(caseResult.Failures, "missing expected anomaly on field: "+wantedField)
		}
	}
	caseResult.Passed = len(caseResult.Failures) == 0
	return caseResult
}

func hasAnomalyField(anomalies []normalize.FieldAnomaly, field string) bool {
	for _, anomaly := range anomalies {
		if anomaly.Field == field {
			return true
		}
	}
	return false
}

func countToolCalls(resp *canonical.Response) int {
	total := 0
	for _, message := range resp.Messages {
		total += len(message.ToolCalls)
	}
	return total
}

func countCitations(resp *canonical.Response) int {
	total := 0
	for _, message := range resp.Messages {
		total += len(message.Citations)
	}
	return total
}

// MarshalReport is a helper for CLI/HTTP consumers.
func MarshalReport(report *Report) ([]byte, error) {
	return json.MarshalIndent(report, "", "  ")
}
