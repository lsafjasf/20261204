package mockdata_test

import (
	"path/filepath"
	"strings"
	"testing"

	"searchfault/internal/faults"
	"searchfault/internal/mockdata"
)

func TestLoadBundledMocks(t *testing.T) {
	config, err := mockdata.Load(filepath.Join("..", "..", "mock"))
	if err != nil {
		t.Fatalf("load mock: %v", err)
	}
	if len(config.Indexes.Indexes) != 4 {
		t.Fatalf("indexes = %d, want 4", len(config.Indexes.Indexes))
	}
	if len(config.Scenarios) != 5 {
		t.Fatalf("scenarios = %d, want 5", len(config.Scenarios))
	}
	wantTimings := map[faults.StageName]int64{
		faults.StageParse:       4,
		faults.StageIndexLookup: 7,
		faults.StageAuthorize:   3,
		faults.StageRetrieve:    28,
		faults.StageRerank:      21,
	}
	for stage, want := range wantTimings {
		if got := config.Timing(stage); got != want {
			t.Errorf("timing %s = %d, want %d", stage, got, want)
		}
	}
	for _, kind := range faults.FailureKinds {
		rule, ok := config.RepairRule(kind)
		if !ok {
			t.Errorf("missing repair rule for %s", kind)
			continue
		}
		if len(rule.SuggestedActions) == 0 {
			t.Errorf("repair rule %s has no actions", kind)
		}
		if len(rule.AffectedStages) == 0 {
			t.Errorf("repair rule %s has no affected stages", kind)
		}
	}
	if config.Sources.Timings == "" || config.Sources.Suggestions == "" {
		t.Fatal("mock source paths are not populated")
	}
	if !strings.Contains(config.Sources.Timings, "stage_timings.json") {
		t.Errorf("timing source = %q", config.Sources.Timings)
	}
}
