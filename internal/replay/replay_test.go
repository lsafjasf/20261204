package replay

import "testing"

import "normgate/internal/samples"

func TestFixedSamplesReplayClean(t *testing.T) {
	manifest, err := samples.Load()
	if err != nil {
		t.Fatalf("load manifest: %v", err)
	}
	if len(manifest.Samples) == 0 {
		t.Fatal("manifest must contain fixed samples")
	}
	report := Run(manifest)
	if report.Failed != 0 {
		for _, result := range report.Cases {
			if !result.Passed {
				t.Errorf("sample %s failed: %v", result.ID, result.Failures)
			}
		}
	}
	if report.Passed != report.Total {
		t.Fatalf("replay totals wrong: %+v", report)
	}
}
