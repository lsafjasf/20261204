package saga

import (
	"fmt"
	"time"
)

// Planner builds a compensation plan from a failed forward run.
type Planner struct {
	Policy ReversibilityPolicy
}

// Build creates a Plan. It only considers completed steps: the failed
// step had no side effect and skipped steps never ran, so neither is
// compensated. Each reversible step gets a brand-new idempotency key;
// the original keys live on in the failure chain / plan for audit.
func (p *Planner) Build(planName string, exec ExecutionResult) (*Plan, error) {
	plan := &Plan{
		ID:             mustKey("plan"),
		PlanName:       planName,
		CreatedAt:      time.Now().UTC(),
		ForwardResults: exec.Results,
		FailureChain:   exec.FailureChain,
	}

	// Undo in reverse order of completion (LIFO), but classify first so
	// the generated JSON keeps a stable, readable structure.
	completed := exec.CompletedSteps()
	for i := len(completed) - 1; i >= 0; i-- {
		step := completed[i]
		kind, advice := p.Policy.Classify(step)

		switch kind {
		case Reversible:
			newKey, err := NewIdempotencyKey("comp")
			if err != nil {
				return nil, err
			}
			plan.Compensations = append(plan.Compensations, CompAction{
				StepID:                 step.ID,
				Tool:                   step.CompensateTool,
				OriginalTool:           step.Tool,
				OriginalIdempotencyKey: step.IdempotencyKey,
				CompensationKey:        newKey,
				Args:                   compensationArgs(step),
				Status:                 "pending",
			})
		case Irreversible:
			plan.ManualItems = append(plan.ManualItems, ManualItem{
				StepID:                 step.ID,
				Tool:                   step.Tool,
				Description:            step.Description,
				OriginalIdempotencyKey: step.IdempotencyKey,
				Advice:                 advice,
				Status:                 "open",
			})
		}
	}
	return plan, nil
}

// compensationArgs mirrors the forward args plus a reference to the
// original step; the mock tools only need a small, explicit payload.
func compensationArgs(step Step) map[string]any {
	args := cloneArgs(step.Args)
	args["undoForStep"] = step.ID
	return args
}

func mustKey(prefix string) string {
	k, err := NewIdempotencyKey(prefix)
	if err != nil {
		panic(fmt.Sprintf("saga: cannot generate key: %v", err))
	}
	return k
}
