// Package replay runs pre-recorded local mock data instead of calling any
// real model or tool. It produces the evaluation numbers used by the
// pre-publish gate and keeps every result fully reproducible.
package replay

import (
	"encoding/json"
	"fmt"
	"os"

	"promptdeploy/internal/manifest"
)

// MetricResult is one mock measurement for one evaluation metric.
type MetricResult struct {
	Metric string  `json:"metric"`
	Value  float64 `json:"value"`
	Pass   bool    `json:"pass"`
	Reason string  `json:"reason,omitempty"`
}

// CallResult records a replayed tool call from the mock tape.
type CallResult struct {
	Tool       string `json:"tool"`
	RequestRef string `json:"requestRef"`
	Status     string `json:"status"`
	DurationMS int64  `json:"durationMs"`
}

// Report is the full simulated result for a manifest.
type Report struct {
	ManifestID string         `json:"manifestId"`
	TapeName   string         `json:"tapeName"`
	AllPassed  bool           `json:"allPassed"`
	Metrics    []MetricResult `json:"metrics"`
	ToolCalls  []CallResult   `json:"toolCalls"`
	Failures   []string       `json:"failures,omitempty"`
}

// Tape is the on-disk mock recording: canned metrics plus tool calls.
type Tape struct {
	Name          string             `json:"name"`
	TargetPrompt  string             `json:"targetPrompt"`
	TargetModel   string             `json:"targetModel"`
	RequiredTools []string           `json:"requiredTools"`
	Metrics       map[string]float64 `json:"metrics"`
	ToolCalls     []CallResult       `json:"toolCalls"`
}

// LoadTape reads a mock tape JSON file.
func LoadTape(path string) (*Tape, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read mock tape %s: %w", path, err)
	}
	var tape Tape
	if err := json.Unmarshal(data, &tape); err != nil {
		return nil, fmt.Errorf("parse mock tape %s: %w", path, err)
	}
	return &tape, nil
}

// Run replays the tape and checks every metric against the manifest
// thresholds. Dependency mismatches between tape and manifest fail the run.
func Run(tape *Tape, m *manifest.Manifest) (*Report, error) {
	manifestID, err := m.ComputeID()
	if err != nil {
		return nil, err
	}
	report := &Report{
		ManifestID: manifestID,
		TapeName:   tape.Name,
		AllPassed:  true,
	}

	if tape.TargetPrompt != "" && tape.TargetPrompt != m.Spec.Prompt.Name+"@"+m.Spec.Prompt.Version {
		report.Failures = append(report.Failures, fmt.Sprintf(
			"mock tape targets prompt %s but manifest uses %s@%s",
			tape.TargetPrompt, m.Spec.Prompt.Name, m.Spec.Prompt.Version))
	}
	if tape.TargetModel != "" && tape.TargetModel != m.Spec.Model.Provider+"/"+m.Spec.Model.Name+"@"+m.Spec.Model.Version {
		report.Failures = append(report.Failures, fmt.Sprintf(
			"mock tape targets model %s but manifest uses %s/%s@%s",
			tape.TargetModel, m.Spec.Model.Provider, m.Spec.Model.Name, m.Spec.Model.Version))
	}

	toolSet := map[string]bool{}
	for _, tool := range m.Spec.Tools {
		toolSet[tool.Name] = true
	}
	for _, required := range tape.RequiredTools {
		if !toolSet[required] {
			report.Failures = append(report.Failures, "mock tape requires tool "+required+" which is absent from the manifest")
		}
	}

	thresholds := map[string]manifest.Threshold{}
	for _, threshold := range m.Spec.EvalThresholds {
		thresholds[threshold.Metric] = threshold
	}
	for metric, threshold := range thresholds {
		value, ok := tape.Metrics[metric]
		if !ok {
			report.AllPassed = false
			report.Metrics = append(report.Metrics, MetricResult{
				Metric: metric,
				Pass:   false,
				Reason: "no mock value recorded for metric",
			})
			continue
		}
		result := MetricResult{Metric: metric, Value: value, Pass: true}
		if threshold.Min != nil && value < *threshold.Min {
			result.Pass = false
			result.Reason = fmt.Sprintf("value %g below min %g", value, *threshold.Min)
		}
		if threshold.Max != nil && value > *threshold.Max {
			result.Pass = false
			result.Reason = fmt.Sprintf("value %g above max %g", value, *threshold.Max)
		}
		if !result.Pass {
			report.AllPassed = false
		}
		report.Metrics = append(report.Metrics, result)
	}

	for _, call := range tape.ToolCalls {
		call.Status = "replayed"
		report.ToolCalls = append(report.ToolCalls, call)
	}
	if len(report.Failures) > 0 {
		report.AllPassed = false
	}
	return report, nil
}
