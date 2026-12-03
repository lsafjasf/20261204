package task

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"longtask/internal/lease"
)

// unhealthy is zero while the heartbeat keeps renewing the lease and flips to
// one after the first renewal failure (including injected mock failures).

// heartbeat renews the lease until the context ends or a renewal fails.
// A failed renewal flips Healthy to false so the executor can observe that it
// can no longer trust its lease; subsequent fenced writes are then rejected.
func (e *Executor) heartbeat(ctx context.Context, wg *sync.WaitGroup, renewer lease.Renewer, taskID string, token uint64) {
	defer wg.Done()
	interval := e.RenewEvery
	if interval <= 0 {
		interval = e.TTL / 3
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := renewer.Renew(taskID, e.ID, token, e.clock()()); err != nil {
				atomic.StoreInt32(&e.unhealthy, 1)
				return
			}
		}
	}
}

func (e *Executor) clock() func() time.Time {
	if e.now != nil {
		return e.now
	}
	return time.Now
}

// Healthy reports whether the heartbeat has kept the lease alive.
func (e *Executor) Healthy() bool { return atomic.LoadInt32(&e.unhealthy) == 0 }
