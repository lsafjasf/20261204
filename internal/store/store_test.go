package store_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"searchfault/internal/faults"
	"searchfault/internal/store"
)

func TestEvidenceAppendOnlyAndComparisonPersistence(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	storage, err := store.New(root)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	faultID := "FLT-TEST-001"
	now := time.Now().UTC()
	first := firstAttempt(now)
	evidence := &faults.Evidence{
		SchemaVersion:   faults.SchemaVersion,
		FaultID:         faultID,
		CreatedAt:       now,
		UpdatedAt:       now,
		Status:          faults.EvidenceOpen,
		OriginalRequest: first.Request,
		LatestRequest:   first.Request,
		Attempts:        []faults.Attempt{first},
	}
	if err := storage.SaveEvidence(ctx, evidence); err != nil {
		t.Fatalf("save evidence: %v", err)
	}
	faultPath, _ := storage.FaultPath(faultID)
	raw, err := os.ReadFile(faultPath)
	if err != nil {
		t.Fatalf("read evidence file: %v", err)
	}
	if !strings.Contains(string(raw), `"failure"`) {
		t.Fatal("evidence JSON does not contain failure proof")
	}

	loaded, err := storage.LoadEvidence(ctx, faultID)
	if err != nil {
		t.Fatalf("load evidence: %v", err)
	}
	loaded.Attempts[0].Failure.Summary = "rewritten history"
	if err := storage.SaveEvidence(ctx, loaded); err == nil {
		t.Fatal("expected append-only guard to reject historical rewrite")
	}

	reloaded, err := storage.LoadEvidence(ctx, faultID)
	if err != nil {
		t.Fatalf("reload evidence: %v", err)
	}
	if reloaded.Attempts[0].Failure.Summary == "rewritten history" {
		t.Fatal("historical attempt was modified on disk")
	}
	after := repairAttempt(now, first.ID)
	reloaded.Attempts = append(reloaded.Attempts, after)
	reloaded.Status = faults.EvidenceRepaired
	reloaded.UpdatedAt = now.Add(time.Second)
	reloaded.LatestRequest = after.Request
	if err := storage.SaveEvidence(ctx, reloaded); err != nil {
		t.Fatalf("append repair attempt: %v", err)
	}
	comparison := faults.BuildComparison(faultID, &reloaded.Attempts[0], &reloaded.Attempts[1])
	comparison.ComparisonID = "CMP-TEST-001"
	if err := storage.AppendComparison(ctx, comparison); err != nil {
		t.Fatalf("append comparison: %v", err)
	}

	restarted, err := store.New(root)
	if err != nil {
		t.Fatalf("restart store: %v", err)
	}
	again, err := restarted.LoadEvidence(ctx, faultID)
	if err != nil {
		t.Fatalf("reload after restart: %v", err)
	}
	if len(again.Attempts) != 2 {
		t.Fatalf("attempts = %d, want 2", len(again.Attempts))
	}
	if again.Attempts[0].Failure == nil || again.Attempts[0].Failure.Kind != faults.FailureRerankError {
		t.Fatal("original failure evidence was not preserved")
	}
	bundle, err := restarted.LoadComparisons(ctx, faultID)
	if err != nil {
		t.Fatalf("load comparisons: %v", err)
	}
	if len(bundle.Comparisons) != 1 || !bundle.Comparisons[0].Resolved {
		t.Fatalf("comparison bundle = %+v", bundle)
	}
	comparisonPath, _ := restarted.ComparisonPath(faultID)
	if _, err := os.Stat(comparisonPath); err != nil {
		t.Fatalf("comparison file: %v", err)
	}
	list, err := restarted.ListEvidence(ctx)
	if err != nil {
		t.Fatalf("list evidence: %v", err)
	}
	if len(list) != 1 || list[0].FaultID != faultID {
		t.Fatalf("list = %+v", list)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("decode raw evidence: %v", err)
	}
	if decoded["schema_version"].(float64) != float64(faults.SchemaVersion) {
		t.Fatalf("schema version = %v", decoded["schema_version"])
	}
}

func TestInvalidFaultID(t *testing.T) {
	storage, err := store.New(t.TempDir())
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	if _, err := storage.LoadEvidence(context.Background(), "../escape"); err == nil {
		t.Fatal("expected invalid id error")
	}
	if _, err := storage.FaultPath("bad/id"); err == nil {
		t.Fatal("expected invalid path error")
	}
}

func firstAttempt(now time.Time) faults.Attempt {
	request := faults.SearchRequest{
		Query:      "退款",
		Index:      "handbook-shadow",
		Tenant:     "acme",
		RerankMode: "auto",
	}
	failure := &faults.Failure{
		Kind:    faults.FailureRerankError,
		Label:   "重排异常",
		Stage:   faults.StageRerank,
		Summary: "rerank worker NaN",
		Diagnostic: faults.Diagnostic{
			Kind:             faults.FailureRerankError,
			Label:            "重排异常",
			Stage:            faults.StageRerank,
			Summary:          "rerank worker NaN",
			Checks:           []faults.EvidenceCheck{{Name: "重排错误", Value: "NaN"}},
			SuggestedActions: []string{"切换安全重排"},
			AffectedStages:   []faults.StageName{faults.StageRerank},
			SuggestionSource: "mock/repair_suggestions.json",
		},
	}
	return faults.Attempt{
		ID:           "ATT-TEST-001",
		Sequence:     1,
		Kind:         "initial",
		CreatedAt:    now,
		FinishedAt:   now,
		Request:      request,
		Outcome:      faults.OutcomeFailure,
		Failure:      failure,
		TimingSource: "mock/stage_timings.json",
		Stages: []faults.StageRun{
			{Stage: faults.StageParse, Label: "查询解析", Status: faults.StageStatusOK, DurationMS: 4},
			{Stage: faults.StageIndexLookup, Label: "索引定位", Status: faults.StageStatusOK, DurationMS: 7},
			{Stage: faults.StageAuthorize, Label: "权限校验", Status: faults.StageStatusOK, DurationMS: 3},
			{Stage: faults.StageRetrieve, Label: "召回检索", Status: faults.StageStatusOK, DurationMS: 28},
			{Stage: faults.StageRerank, Label: "重排", Status: faults.StageStatusFailed, DurationMS: 21},
		},
		TotalStageMS: 63,
		RerunStageMS: 63,
	}
}

func repairAttempt(now time.Time, previousID string) faults.Attempt {
	request := faults.SearchRequest{
		Query:      "退款",
		Index:      "handbook-shadow",
		Tenant:     "acme",
		RerankMode: "safe",
	}
	return faults.Attempt{
		ID:                "ATT-TEST-002",
		Sequence:          2,
		Kind:              "repair",
		CreatedAt:         now.Add(time.Second),
		FinishedAt:        now.Add(time.Second),
		Request:           request,
		Outcome:           faults.OutcomeSuccess,
		TimingSource:      "mock/stage_timings.json",
		RepairOfAttemptID: previousID,
		RerunStages:       []faults.StageName{faults.StageRerank},
		ReusedStages:      []faults.StageName{faults.StageParse, faults.StageIndexLookup, faults.StageAuthorize, faults.StageRetrieve},
		Stages: []faults.StageRun{
			{Stage: faults.StageParse, Label: "查询解析", Status: faults.StageStatusReused, DurationMS: 4},
			{Stage: faults.StageIndexLookup, Label: "索引定位", Status: faults.StageStatusReused, DurationMS: 7},
			{Stage: faults.StageAuthorize, Label: "权限校验", Status: faults.StageStatusReused, DurationMS: 3},
			{Stage: faults.StageRetrieve, Label: "召回检索", Status: faults.StageStatusReused, DurationMS: 28},
			{Stage: faults.StageRerank, Label: "重排", Status: faults.StageStatusOK, DurationMS: 21},
		},
		TotalStageMS:  63,
		RerunStageMS:  21,
		ReusedStageMS: 42,
	}
}
