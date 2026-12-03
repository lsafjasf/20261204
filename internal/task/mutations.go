package task

import (
	"fmt"

	"longtask/internal/lease"
)

// guard verifies the caller still owns an active, current lease. Every state
// mutation funnels through here, so a fenced-off old executor cannot write.
func (svc *Service) guard(id, executorID string, token uint64) error {
	if err := svc.leases.CheckWritable(id, executorID, token); err != nil {
		return err
	}
	return nil
}

// MarkRunning transitions a queued task to running under lease protection.
func (svc *Service) MarkRunning(id, executorID string, token uint64) (*Task, error) {
	return svc.mutate(id, executorID, token, func(doc *Task) error {
		if doc.Status != StatusQueued && doc.Status != StatusRunning {
			return fmt.Errorf("%w: status %s", ErrTaskNotActive, doc.Status)
		}
		doc.Status = StatusRunning
		doc.ExecutorID = executorID
		doc.FencingToken = token
		return nil
	})
}

// StartStep marks a pending step running and stamps the fencing token.
func (svc *Service) StartStep(id, executorID string, token uint64, index int) (*Task, error) {
	return svc.mutate(id, executorID, token, func(doc *Task) error {
		if index < 0 || index >= len(doc.Steps) {
			return fmt.Errorf("task: step index %d out of range", index)
		}
		if doc.Steps[index].State != StepPending {
			return fmt.Errorf("%w: step %d is %s", ErrStepConflict, index, doc.Steps[index].State)
		}
		doc.Steps[index].State = StepRunning
		doc.Steps[index].StartedAt = svc.now()
		doc.Steps[index].FencingToken = token
		doc.CurrentStep = index
		doc.Status = StatusRunning
		doc.ExecutorID = executorID
		doc.FencingToken = token
		return nil
	})
}

// FinishStep records a completed step and advances the cursor.
func (svc *Service) FinishStep(id, executorID string, token uint64, index int, stepErr error) (*Task, error) {
	return svc.mutate(id, executorID, token, func(doc *Task) error {
		if index < 0 || index >= len(doc.Steps) {
			return fmt.Errorf("task: step index %d out of range", index)
		}
		step := &doc.Steps[index]
		if step.State != StepRunning {
			return fmt.Errorf("%w: step %d is %s", ErrStepConflict, index, step.State)
		}
		step.FinishedAt = svc.now()
		step.FencingToken = token
		if stepErr != nil {
			step.State = StepFailed
			step.Error = stepErr.Error()
			doc.Status = StatusFailed
			doc.FailureReason = stepErr.Error()
			return nil
		}
		step.State = StepSucceeded
		if index == len(doc.Steps)-1 {
			doc.Status = StatusSucceeded
		}
		return nil
	})
}

// Cancel implements user cancellation. It cancels the lease and marks every
// not-started step as canceled; running and completed steps are preserved.
func (svc *Service) Cancel(id, reason string) (*Task, error) {
	release, err := svc.store.Lock("task:" + id)
	if err != nil {
		return nil, err
	}
	defer release()

	doc, err := svc.Get(id)
	if err != nil {
		return nil, err
	}
	if err := svc.leases.Cancel(id); err != nil {
		return nil, err
	}
	now := svc.now()
	for i := range doc.Steps {
		if doc.Steps[i].State == StepPending {
			doc.Steps[i].State = StepCanceled
			doc.Steps[i].FinishedAt = now
			doc.Steps[i].Error = reason
		}
	}
	if doc.Status == StatusQueued || doc.Status == StatusRunning {
		doc.Status = StatusCanceled
	}
	doc.CanceledAt = now
	doc.FailureReason = reason
	if err := svc.save(doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// Fail marks the whole task failed while preserving step history.
func (svc *Service) Fail(id, executorID string, token uint64, cause error) (*Task, error) {
	return svc.mutate(id, executorID, token, func(doc *Task) error {
		doc.Status = StatusFailed
		doc.FailureReason = cause.Error()
		for i := range doc.Steps {
			if doc.Steps[i].State == StepPending {
				doc.Steps[i].State = StepCanceled
			}
		}
		return nil
	})
}

func (svc *Service) mutate(id, executorID string, token uint64, apply func(*Task) error) (*Task, error) {
	release, err := svc.store.Lock("task:" + id)
	if err != nil {
		return nil, err
	}
	defer release()
	if err := svc.guard(id, executorID, token); err != nil {
		return nil, err
	}

	doc, err := svc.Get(id)
	if err != nil {
		return nil, err
	}
	if doc.Status == StatusCanceled {
		return nil, fmt.Errorf("%w: task canceled", ErrTaskNotActive)
	}
	if err := apply(doc); err != nil {
		return nil, err
	}
	if err := svc.save(doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// ErrLeaseFenced is exported for callers that want the fencing sentinel.
var ErrLeaseFenced = lease.ErrFencingViolation

// ErrNoLease is exported for callers that want the holder sentinel.
var ErrNoLease = lease.ErrNotLeaseHolder
