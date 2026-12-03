package saga

import "time"

// ExecutionResult captures what happened during one forward run.
type ExecutionResult struct {
	Results      []StepResult
	FailureChain []FailureLink
	FailedAt     string // StepID of the failing step; "" means all succeeded
}

// Executor runs planned steps against a mock runtime and stops at the
// first failure, preserving a full chain of the failed invocation.
type Executor struct {
	Runtime *MockRuntime
}

func (e *Executor) Run(steps []Step) ExecutionResult {
	res := ExecutionResult{}

	for _, step := range steps {
		start := time.Now()
		_, err := e.Runtime.Invoke(step.Tool, step.IdempotencyKey, step.Args)
		end := time.Now()

		if err != nil {
			res.Results = append(res.Results, StepResult{
				Step: step, Status: StatusFailed,
				StartedAt: start, EndedAt: end, Error: err.Error(),
			})
			res.FailedAt = step.ID
			// Preserve the original failing chain verbatim, including the
			// original idempotency key and attempted arguments.
			res.FailureChain = append(res.FailureChain, FailureLink{
				StepID:         step.ID,
				Tool:           step.Tool,
				IdempotencyKey: step.IdempotencyKey,
				AttemptedArgs:  cloneArgs(step.Args),
				Error:          err.Error(),
			})
			// Remaining steps never execute and are recorded as skipped.
			for _, rest := range steps[len(res.Results):] {
				res.Results = append(res.Results, StepResult{
					Step: rest, Status: StatusSkipped,
					StartedAt: end, EndedAt: end,
				})
			}
			return res
		}

		res.Results = append(res.Results, StepResult{
			Step: step, Status: StatusCompleted,
			StartedAt: start, EndedAt: end,
		})
	}
	return res
}

// CompletedSteps returns only the steps that actually produced side effects.
func (r ExecutionResult) CompletedSteps() []Step {
	var out []Step
	for _, sr := range r.Results {
		if sr.Status == StatusCompleted {
			out = append(out, sr.Step)
		}
	}
	return out
}
