package replay

import (
	"testing"

	"promptdeploy/internal/manifest"
)

func TestRunPassesWhenMetricsMeetThresholds(t *testing.T) {
	minAccuracy, maxLatency := 0.9, 2000.0
	m := &manifest.Manifest{
		Spec: manifest.Spec{
			Prompt: manifest.PromptRef{Name: "p", Version: "1"},
			Model:  manifest.ModelRef{Provider: "x", Name: "m", Version: "1"},
			Tools:  []manifest.ToolRef{{Name: "ticket-lookup", Version: "1"}},
			EvalThresholds: []manifest.Threshold{
				{Metric: "accuracy", Min: &minAccuracy},
				{Metric: "latencyP95Ms", Max: &maxLatency},
			},
		},
	}
	tape := &Tape{
		Name:          "t",
		TargetPrompt:  "p@1",
		TargetModel:   "x/m@1",
		RequiredTools: []string{"ticket-lookup"},
		Metrics:       map[string]float64{"accuracy": 0.95, "latencyP95Ms": 1500},
	}
	report, err := Run(tape, m)
	if err != nil {
		t.Fatal(err)
	}
	if !report.AllPassed {
		t.Fatalf("expected all metrics to pass, got failures=%v", report.Failures)
	}
	if len(report.ToolCalls) != 0 {
		t.Fatal("expected no tool calls on empty tape")
	}
}

func TestRunFailsOnThresholdBreachAndDependencyMismatch(t *testing.T) {
	minAccuracy := 0.9
	m := &manifest.Manifest{
		Spec: manifest.Spec{
			Prompt: manifest.PromptRef{Name: "p", Version: "1"},
			Model:  manifest.ModelRef{Provider: "x", Name: "m", Version: "1"},
			EvalThresholds: []manifest.Threshold{
				{Metric: "accuracy", Min: &minAccuracy},
			},
		},
	}
	tape := &Tape{
		Name:          "t",
		TargetModel:   "x/other@9",
		RequiredTools: []string{"missing-tool"},
		Metrics:       map[string]float64{"accuracy": 0.5},
	}
	report, err := Run(tape, m)
	if err != nil {
		t.Fatal(err)
	}
	if report.AllPassed {
		t.Fatal("expected failed report")
	}
	if len(report.Metrics) != 1 || report.Metrics[0].Pass {
		t.Fatalf("expected accuracy metric to fail, got %+v", report.Metrics)
	}
	if len(report.Failures) != 2 {
		t.Fatalf("expected 2 dependency failures, got %v", report.Failures)
	}
}
