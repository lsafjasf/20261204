package subscriber

import (
	"context"
	"time"

	"eventsub/internal/store"
)

const maxBackoff = 5 * time.Second

func nextBackoff(current time.Duration) time.Duration {
	if current == 0 {
		return 10 * time.Millisecond
	}
	next := current * 2
	if next > maxBackoff {
		return maxBackoff
	}
	return next
}

func (s *Subscriber) snapshotCursor() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastSequence
}

// waitIfPaused blocks while recovery is paused. The gate channel is closed by
// Resume, which wakes every blocked goroutine at the same time.
func (s *Subscriber) waitIfPaused(ctx context.Context) error {
	s.mu.Lock()
	gate := s.pauseGate
	paused := s.paused
	s.mu.Unlock()
	if !paused {
		return nil
	}
	select {
	case <-gate:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Subscriber) connected(cursor int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cursor > 0 {
		s.reconnects++
		watermark := s.source.Watermark()
		s.recovery = &RecoveryInfo{
			FromSequence: cursor,
			FromEventID:  s.lastEventID,
			Watermark:    watermark,
			StartedAt:    time.Now().UTC(),
		}
		if cursor >= watermark {
			// Nothing left to replay: recovery ends immediately even though
			// the record still documents where replay started from.
			s.state = StateRunning
			s.recovery.InProgress = false
			s.recovery.FinishedAt = time.Now().UTC()
		} else {
			s.state = StateCatchingUp
			s.recovery.InProgress = true
		}
	} else {
		s.state = StateRunning
	}
	s.lastError = ""
}

func (s *Subscriber) markReconnect(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = StateReconnecting
	s.lastError = err.Error()
	if s.recovery != nil && s.recovery.InProgress {
		// Recovery stays in progress: the next connection continues from the
		// same archived cursor and will display the same recovery position.
		s.recovery.Watermark = s.source.Watermark()
	}
}

// refreshStateAfterAck flips catching-up back to running once the cursor has
// caught up with the source's current high-water mark.
func (s *Subscriber) refreshStateAfterAck(cursor int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.paused {
		s.state = StatePaused
		return
	}
	if s.recovery != nil && s.recovery.InProgress && cursor >= s.source.Watermark() {
		s.recovery.InProgress = false
		s.recovery.FinishedAt = time.Now().UTC()
		s.state = StateRunning
	} else if s.state != StateReconnecting {
		s.state = StateRunning
	}
}

// Snapshot returns a point-in-time status copy for the HTTP API.
func (s *Subscriber) Snapshot() Status {
	ledger, err := s.store.LoadDedup()
	if err != nil {
		s.mu.Lock()
		s.lastError = err.Error()
		s.mu.Unlock()
	}
	rejected, err := s.store.LoadRejected()
	if err != nil {
		s.mu.Lock()
		s.lastError = err.Error()
		s.mu.Unlock()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	status := Status{
		State:             s.state,
		Paused:            s.paused,
		LastSequence:      s.lastSequence,
		NextExpected:      s.lastSequence + 1,
		LastEventID:       s.lastEventID,
		LastAckedAt:       s.lastAckedAt,
		Reconnects:        s.reconnects,
		ProcessedCount:    s.processed,
		DuplicateCount:    s.duplicates,
		BufferedCount:     len(s.reorder),
		RejectedCount:     s.rejected,
		ReorderedBuffered: s.reordered,
		RegisteredSchemas: s.registry.Schemas(),
		DedupLedger:       store.SortedDedup(ledger),
		RejectedLedger:    rejected,
		LastError:         s.lastError,
	}
	if s.recovery != nil {
		copy := *s.recovery
		status.Recovery = &copy
	}
	return status
}

// TriggerDisconnect asks the mock source to drop the current stream, which
// exercises cursor-based recovery end to end.
func (s *Subscriber) TriggerDisconnect() {
	type disconnector interface{ SimulateDisconnect() }
	if source, ok := s.source.(disconnector); ok {
		source.SimulateDisconnect()
	}
}
