package task

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"longtask/internal/lease"
)

// StepFunc executes one step. It receives the step index and name.
type StepFunc func(ctx context.Context, index int, name string) error

// Executor drives one task at a time under a renewable lease.
type Executor struct {
	ID         string
	Leases     *lease.Manager
	Tasks      *Service
	TTL        time.Duration
	RenewEvery time.Duration
	Renewer    lease.Renewer
	Work       StepFunc

	now       func() time.Time
	unhealthy int32
}

// Run acquires the lease (taking over if the prior one has expired) and
// executes pending steps until completion, cancellation, or lease loss.
func (e *Executor) Run(ctx context.Context, taskID string) (*Task, error) {
	if e.Work == nil {
		e.Work = func(ctx context.Context, index int, name string) error { return nil }
	}
	renewer := e.Renewer
	if renewer == nil {
		renewer = e.Leases.AsRenewer()
	}

	grant, err := e.Leases.Acquire(taskID, e.ID, e.TTL)
	if err != nil {
		return nil, fmt.Errorf("executor %s: acquire: %w", e.ID, err)
	}
	token := grant.FencingToken

	hbCtx, stopHeartbeat := context.WithCancel(ctx)
	var hbWG sync.WaitGroup
	hbWG.Add(1)
	go e.heartbeat(hbCtx, &hbWG, renewer, taskID, token)

	doc, runErr := e.runSteps(ctx, taskID, token)

	stopHeartbeat()
	hbWG.Wait()

	if runErr == nil && doc != nil && doc.Status == StatusSucceeded {
		if err := e.Leases.Release(taskID, e.ID, token); err != nil &&
			!errors.Is(err, lease.ErrFencingViolation) {
			return doc, err
		}
	}
	return doc, runErr
}

func (e *Executor) runSteps(ctx context.Context, taskID string, token uint64) (*Task, error) {
	if _, err := e.Tasks.MarkRunning(taskID, e.ID, token); err != nil {
		return nil, e.mapLeaseError(err)
	}
	doc, err := e.Tasks.Get(taskID)
	if err != nil {
		return nil, err
	}
	for index := range doc.Steps {
		if ctx.Err() != nil {
			return doc, ctx.Err()
		}
		// Re-read: a cancel or takeover may have changed the document.
		doc, err = e.Tasks.Get(taskID)
		if err != nil {
			return nil, err
		}
		if doc.Status == StatusCanceled {
			return doc, fmt.Errorf("executor %s: %w", e.ID, lease.ErrLeaseCanceled)
		}
		if doc.Steps[index].State != StepPending {
			continue // steps completed by a previous holder
		}
		if _, err := e.Tasks.StartStep(taskID, e.ID, token, index); err != nil {
			return doc, e.mapLeaseError(err)
		}
		stepErr := e.Work(ctx, index, doc.Steps[index].Name)
		if _, err := e.Tasks.FinishStep(taskID, e.ID, token, index, stepErr); err != nil {
			return doc, e.mapLeaseError(err)
		}
		if stepErr != nil {
			return e.Tasks.Get(taskID)
		}
	}
	return e.Tasks.Get(taskID)
}

func (e *Executor) mapLeaseError(err error) error {
	switch {
	case errors.Is(err, lease.ErrFencingViolation),
		errors.Is(err, lease.ErrNotLeaseHolder),
		errors.Is(err, lease.ErrLeaseCanceled):
		return fmt.Errorf("executor %s lost the lease: %w", e.ID, err)
	default:
		return err
	}
}
