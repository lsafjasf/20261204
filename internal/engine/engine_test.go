package engine_test

import (
	"path/filepath"
	"strings"
	"testing"

	"searchfault/internal/engine"
	"searchfault/internal/faults"
	"searchfault/internal/mockdata"
)

func TestFiveFailureKindsAndDiagnostics(t *testing.T) {
	config := loadConfig(t)
	search := engine.New(config)
	wantKind := map[string]faults.FailureKind{
		"unresolved":        faults.FailureUnresolved,
		"no-match":          faults.FailureNoMatch,
		"permission-denied": faults.FailurePermissionDenied,
		"index-missing":     faults.FailureIndexMissing,
		"rerank-error":      faults.FailureRerankError,
	}
	wantStage := map[faults.FailureKind]faults.StageName{
		faults.FailureUnresolved:       faults.StageParse,
		faults.FailureNoMatch:          faults.StageRetrieve,
		faults.FailurePermissionDenied: faults.StageAuthorize,
		faults.FailureIndexMissing:     faults.StageIndexLookup,
		faults.FailureRerankError:      faults.StageRerank,
	}
	for _, scenario := range config.Scenarios {
		t.Run(scenario.ID, func(t *testing.T) {
			attempt, err := search.Search(scenario.Request)
			if err != nil {
				t.Fatalf("search: %v", err)
			}
			if attempt.Outcome != faults.OutcomeFailure || attempt.Failure == nil {
				t.Fatalf("outcome=%s failure=%+v, want failure", attempt.Outcome, attempt.Failure)
			}
			kind := wantKind[scenario.ID]
			if attempt.Failure.Kind != kind {
				t.Fatalf("kind = %s, want %s", attempt.Failure.Kind, kind)
			}
			stage := wantStage[kind]
			if attempt.Failure.Stage != stage {
				t.Fatalf("stage = %s, want %s", attempt.Failure.Stage, stage)
			}
			diagnostic := attempt.Failure.Diagnostic
			if len(diagnostic.Checks) == 0 {
				t.Error("diagnostic has no evidence checks")
			}
			if len(diagnostic.SuggestedActions) == 0 {
				t.Error("diagnostic has no suggested actions")
			}
			if len(diagnostic.AffectedStages) == 0 {
				t.Error("diagnostic has no affected stages")
			}
			if !strings.Contains(diagnostic.SuggestionSource, "repair_suggestions.json") {
				t.Errorf("suggestion source = %q", diagnostic.SuggestionSource)
			}
			if !strings.Contains(attempt.TimingSource, "stage_timings.json") {
				t.Errorf("timing source = %q", attempt.TimingSource)
			}
			if kind == faults.FailurePermissionDenied && len(attempt.State.Documents) != 0 {
				t.Error("permission failure retained unauthorized candidate documents")
			}
			if len(attempt.Stages) != len(faults.StageOrder) {
				t.Fatalf("stages = %d, want %d", len(attempt.Stages), len(faults.StageOrder))
			}
			failedSeen := false
			for _, run := range attempt.Stages {
				if run.Stage == stage {
					failedSeen = true
					if run.Status != faults.StageStatusFailed {
						t.Errorf("failure stage status = %s, want failed", run.Status)
					}
				} else if failedSeen {
					if run.Status != faults.StageStatusSkipped {
						t.Errorf("post-failure stage %s status = %s, want skipped", run.Stage, run.Status)
					}
				}
				if run.Status != faults.StageStatusSkipped && run.DurationMS != config.Timing(run.Stage) {
					t.Errorf("stage %s duration = %d, want mock %d", run.Stage, run.DurationMS, config.Timing(run.Stage))
				}
			}
			if !failedSeen {
				t.Fatalf("failure stage %s not present", stage)
			}
		})
	}
}

func TestRepairOnlyRerunsAffectedStages(t *testing.T) {
	config := loadConfig(t)
	search := engine.New(config)
	wantRerun := map[string][]faults.StageName{
		"unresolved":        faults.StageOrder,
		"no-match":          {faults.StageParse, faults.StageRetrieve, faults.StageRerank},
		"permission-denied": {faults.StageIndexLookup, faults.StageAuthorize, faults.StageRetrieve, faults.StageRerank},
		"index-missing":     {faults.StageIndexLookup, faults.StageAuthorize, faults.StageRetrieve, faults.StageRerank},
		"rerank-error":      {faults.StageRerank},
	}
	for _, scenario := range config.Scenarios {
		t.Run(scenario.ID, func(t *testing.T) {
			before, err := search.Search(scenario.Request)
			if err != nil {
				t.Fatalf("search: %v", err)
			}
			originalFailure := before.Failure
			after, err := search.Repair(&before, faults.SearchRequest{})
			if err != nil {
				t.Fatalf("repair: %v", err)
			}
			if after.Outcome != faults.OutcomeSuccess || after.Failure != nil {
				t.Fatalf("repair outcome = %s, failure=%+v", after.Outcome, after.Failure)
			}
			if strings.Join(stageStrings(after.RerunStages), "|") != strings.Join(stageStrings(wantRerun[scenario.ID]), "|") {
				t.Errorf("rerun stages = %v, want %v", after.RerunStages, wantRerun[scenario.ID])
			}
			wantReused := complement(wantRerun[scenario.ID])
			if strings.Join(stageStrings(after.ReusedStages), "|") != strings.Join(stageStrings(wantReused), "|") {
				t.Errorf("reused stages = %v, want %v", after.ReusedStages, wantReused)
			}
			if after.RerunStageMS != sumTimings(config, after.RerunStages) {
				t.Errorf("rerun ms = %d, want %d", after.RerunStageMS, sumTimings(config, after.RerunStages))
			}
			if after.ReusedStageMS != sumTimings(config, after.ReusedStages) {
				t.Errorf("reused ms = %d, want %d", after.ReusedStageMS, sumTimings(config, after.ReusedStages))
			}
			for _, run := range after.Stages {
				rerun := containsStage(after.RerunStages, run.Stage)
				reused := containsStage(after.ReusedStages, run.Stage)
				if rerun && run.Status != faults.StageStatusOK {
					t.Errorf("rerun stage %s status = %s", run.Stage, run.Status)
				}
				if reused && run.Status != faults.StageStatusReused {
					t.Errorf("reused stage %s status = %s", run.Stage, run.Status)
				}
				if reused && run.ReusedFrom != before.ID {
					t.Errorf("reused stage %s from = %q, want %q", run.Stage, run.ReusedFrom, before.ID)
				}
			}
			if before.Failure != originalFailure || before.Failure == nil {
				t.Error("repair mutated the historical failure attempt")
			}
			comparison := faults.BuildComparison("FLT-TEST", &before, &after)
			if !comparison.Resolved {
				t.Error("comparison not marked resolved")
			}
			if strings.Join(stageStrings(comparison.ReusedStages), "|") != strings.Join(stageStrings(wantReused), "|") {
				t.Errorf("comparison reused stages = %v", comparison.ReusedStages)
			}
			if comparison.Before.TotalStageMS != before.TotalStageMS || comparison.After.TotalStageMS != after.TotalStageMS {
				t.Error("comparison does not preserve before/after timings")
			}
		})
	}
}

func loadConfig(t *testing.T) *mockdata.Config {
	t.Helper()
	config, err := mockdata.Load(filepath.Join("..", "..", "mock"))
	if err != nil {
		t.Fatalf("load mock: %v", err)
	}
	return config
}

func stageStrings(stages []faults.StageName) []string {
	out := make([]string, 0, len(stages))
	for _, stage := range stages {
		out = append(out, string(stage))
	}
	return out
}

func containsStage(stages []faults.StageName, want faults.StageName) bool {
	for _, stage := range stages {
		if stage == want {
			return true
		}
	}
	return false
}

func complement(rerun []faults.StageName) []faults.StageName {
	var reused []faults.StageName
	for _, stage := range faults.StageOrder {
		if !containsStage(rerun, stage) {
			reused = append(reused, stage)
		}
	}
	return reused
}

func sumTimings(config *mockdata.Config, stages []faults.StageName) int64 {
	var total int64
	for _, stage := range stages {
		total += config.Timing(stage)
	}
	return total
}
