package demo

import (
	"context"
	"fmt"
	"time"

	"searchfault/internal/engine"
	"searchfault/internal/faults"
	"searchfault/internal/idgen"
	"searchfault/internal/mockdata"
	"searchfault/internal/store"
)

type Result struct {
	FaultID  string
	Scenario string
	Failure  faults.FailureKind
	Repaired bool
}

func Seed(ctx context.Context, config *mockdata.Config, search *engine.Engine, storage *store.Store, repair bool) ([]Result, error) {
	results := make([]Result, 0, len(config.Scenarios))
	for _, scenario := range config.Scenarios {
		attempt, err := search.Search(scenario.Request)
		if err != nil {
			return nil, fmt.Errorf("scenario %s: %w", scenario.ID, err)
		}
		if attempt.Failure == nil {
			return nil, fmt.Errorf("scenario %s did not produce the expected failure", scenario.ID)
		}
		now := time.Now().UTC()
		faultID := idgen.New("FLT")
		evidence := &faults.Evidence{
			SchemaVersion:   faults.SchemaVersion,
			FaultID:         faultID,
			CreatedAt:       now,
			UpdatedAt:       now,
			Status:          faults.EvidenceOpen,
			OriginalRequest: attempt.Request,
			LatestRequest:   attempt.Request,
			Attempts:        []faults.Attempt{attempt},
		}
		if err := storage.SaveEvidence(ctx, evidence); err != nil {
			return nil, fmt.Errorf("save scenario %s evidence: %w", scenario.ID, err)
		}
		result := Result{
			FaultID:  faultID,
			Scenario: scenario.Title,
			Failure:  attempt.Failure.Kind,
		}
		if repair {
			repaired, err := search.Repair(&attempt, faults.SearchRequest{})
			if err != nil {
				return nil, fmt.Errorf("repair scenario %s: %w", scenario.ID, err)
			}
			repaired.Sequence = len(evidence.Attempts) + 1
			evidence.Attempts = append(evidence.Attempts, repaired)
			evidence.UpdatedAt = time.Now().UTC()
			evidence.LatestRequest = repaired.Request
			if repaired.Outcome == faults.OutcomeSuccess {
				evidence.Status = faults.EvidenceRepaired
				result.Repaired = true
			} else {
				evidence.Status = faults.EvidenceRepairFailed
			}
			comparison := faults.BuildComparison(faultID, &attempt, &repaired)
			comparison.ComparisonID = idgen.New("CMP")
			if err := storage.SaveEvidence(ctx, evidence); err != nil {
				return nil, fmt.Errorf("save repaired scenario %s: %w", scenario.ID, err)
			}
			if err := storage.AppendComparison(ctx, comparison); err != nil {
				return nil, fmt.Errorf("save scenario %s comparison: %w", scenario.ID, err)
			}
		}
		results = append(results, result)
	}
	return results, nil
}
