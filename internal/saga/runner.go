package saga

import (
	"fmt"
	"time"
)

// Runner executes a plan's automated compensations against the mock runtime.
// It never replays the original forward chain: every action uses its own
// fresh CompensationKey, so running the same plan twice is idempotent.
type Runner struct {
	Runtime *MockRuntime
}

func (r *Runner) Apply(plan *Plan) error {
	for i := range plan.Compensations {
		action := &plan.Compensations[i]
		// Always go through the runtime: its idempotency-key journal turns a
		// replay into duplicate-skipped instead of a second real side effect.
		dup, err := r.Runtime.Invoke(action.Tool, action.CompensationKey, action.Args)
		now := time.Now().UTC()
		switch {
		case err != nil:
			action.Status = "error"
			action.Error = err.Error()
			return fmt.Errorf("compensation %s failed: %w", action.StepID, err)
		case dup:
			// Keep the historical "compensated" state once a real undo has
			// happened; duplicate-skipped only describes a never-applied retry.
			if action.Status != "compensated" {
				action.Status = "duplicate-skipped"
				action.ExecutedAt = &now
			}
		default:
			action.Status = "compensated"
			action.ExecutedAt = &now
		}
	}
	return nil
}
