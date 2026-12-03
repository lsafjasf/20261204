// Package subscriber runs the durable event-consumption loop: it records a
// cursor for every acknowledged event, resumes from the last confirmed event
// after a disconnect, deduplicates repeated deliveries, reorders events that
// arrive out of sequence, dead-letters messages whose schema no registered
// handler accepts, and allows recovery to be paused and resumed.
package subscriber

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"eventsub/internal/event"
	"eventsub/internal/registry"
	"eventsub/internal/store"
)

// State is the subscription state shown on the status page.
type State string

const (
	StateStarting     State = "starting"
	StateRunning      State = "running"
	StateReconnecting State = "reconnecting"
	StateCatchingUp   State = "catching-up"
	StatePaused       State = "paused"
	StateStopped      State = "stopped"
)

// EventSource is the subset of the mock source the subscriber depends on.
type EventSource interface {
	Subscribe(ctx context.Context, afterSequence int64) (<-chan event.Event, <-chan error, error)
	Watermark() int64
	Release()
}

type decision string

const (
	decisionProcess decision = "process"
	decisionBuffer  decision = "buffer"
	decisionDrop    decision = "drop"
)

// RecoveryInfo describes the most recent (or ongoing) disconnect recovery,
// including the exact position replay started from.
type RecoveryInfo struct {
	InProgress   bool      `json:"in_progress"`
	FromSequence int64     `json:"from_sequence"`
	FromEventID  string    `json:"from_event_id"`
	Watermark    int64     `json:"watermark"`
	StartedAt    time.Time `json:"started_at"`
	FinishedAt   time.Time `json:"finished_at,omitempty"`
}

// Status is the snapshot served by the HTTP API.
type Status struct {
	State             State                  `json:"state"`
	Paused            bool                   `json:"paused"`
	LastSequence      int64                  `json:"last_sequence"`
	NextExpected      int64                  `json:"next_expected"`
	LastEventID       string                 `json:"last_event_id"`
	LastAckedAt       time.Time              `json:"last_acked_at"`
	Reconnects        int                    `json:"reconnects"`
	Recovery          *RecoveryInfo          `json:"recovery,omitempty"`
	ProcessedCount    int                    `json:"processed_count"`
	DuplicateCount    int                    `json:"duplicate_count"`
	BufferedCount     int                    `json:"buffered_count"`
	RejectedCount     int                    `json:"rejected_count"`
	ReorderedBuffered int                    `json:"reordered_buffered"`
	RegisteredSchemas []string               `json:"registered_schemas"`
	DedupLedger       []store.DedupRecord    `json:"dedup_ledger"`
	RejectedLedger    []store.RejectedRecord `json:"rejected_ledger"`
	LastError         string                 `json:"last_error,omitempty"`
}

// Subscriber consumes events from an EventSource.
type Subscriber struct {
	source   EventSource
	registry *registry.Registry
	store    *store.Store
	logger   *log.Logger

	mu sync.Mutex

	state        State
	paused       bool
	pauseGate    chan struct{}
	lastSequence int64
	lastEventID  string
	lastAckedAt  time.Time

	seenIDs map[string]struct{}
	reorder map[int64]event.Event

	processed  int
	duplicates int
	reordered  int
	rejected   int

	reconnects int
	recovery   *RecoveryInfo
	lastError  string
}

func New(source EventSource, reg *registry.Registry, st *store.Store, logger *log.Logger) (*Subscriber, error) {
	cursor, err := st.LoadCursor()
	if err != nil {
		return nil, err
	}
	ledger, err := st.LoadDedup()
	if err != nil {
		return nil, err
	}
	sub := &Subscriber{
		source:       source,
		registry:     reg,
		store:        st,
		logger:       logger,
		state:        StateStarting,
		pauseGate:    make(chan struct{}),
		lastSequence: cursor.LastSequence,
		lastEventID:  cursor.LastEventID,
		lastAckedAt:  cursor.LastAckedAt,
		seenIDs:      make(map[string]struct{}),
		reorder:      make(map[int64]event.Event),
	}
	close(sub.pauseGate)
	for _, record := range ledger {
		sub.seenIDs[record.EventID] = struct{}{}
	}
	return sub, nil
}

// Pause suspends recovery and event processing. Already buffered events stay
// buffered and the cursor is not rewound.
func (s *Subscriber) Pause() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.paused {
		return
	}
	s.paused = true
	s.state = StatePaused
	s.pauseGate = make(chan struct{})
	s.logger.Printf("subscriber paused at sequence %d", s.lastSequence)
}

// Resume continues from the exact position where processing was paused.
func (s *Subscriber) Resume() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.paused {
		return
	}
	s.paused = false
	s.state = StateRunning
	gate := s.pauseGate
	s.pauseGate = make(chan struct{})
	close(gate)
	s.logger.Printf("subscriber resumed from sequence %d", s.lastSequence)
}

// Run blocks until ctx is canceled or an unrecoverable error occurs. Every
// reconnect calls Subscribe with the last confirmed cursor, so the external
// system replays from exactly that position.
func (s *Subscriber) Run(ctx context.Context) error {
	defer func() {
		s.mu.Lock()
		s.state = StateStopped
		s.mu.Unlock()
		s.source.Release()
	}()

	var backoff time.Duration
	for {
		if err := s.waitIfPaused(ctx); err != nil {
			return nil
		}

		cursor := s.snapshotCursor()
		events, errs, err := s.source.Subscribe(ctx, cursor)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return nil
			}
			return err
		}
		s.connected(cursor)
		backoff = 0

		streamErr := s.consume(ctx, events, errs)
		s.source.Release()
		if errors.Is(streamErr, context.Canceled) || ctx.Err() != nil {
			return nil
		}

		s.markReconnect(streamErr)
		backoff = nextBackoff(backoff)
		s.logger.Printf("stream ended: %v; reconnecting after %s from sequence %d",
			streamErr, backoff, s.snapshotCursor())
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			return nil
		}
	}
}

func (s *Subscriber) consume(ctx context.Context, events <-chan event.Event, errs <-chan error) error {
	for {
		if err := s.waitIfPaused(ctx); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err, ok := <-errs:
			if ok && err != nil {
				return err
			}
			if !ok {
				return errors.New("event stream closed without error")
			}
		case evt, ok := <-events:
			if !ok {
				return errors.New("event channel closed")
			}
			if err := s.handleEvent(ctx, evt); err != nil {
				return err
			}
		}
	}
}

func (s *Subscriber) handleEvent(ctx context.Context, evt event.Event) error {
	action := s.classify(evt)
	now := time.Now().UTC()

	switch action {
	case decisionDrop:
		s.mu.Lock()
		s.duplicates++
		s.mu.Unlock()
		return s.store.AppendDedup(store.DedupRecord{
			EventID: evt.ID, Sequence: evt.Sequence,
			Reason: "duplicate", ObservedAt: now,
		})
	case decisionBuffer:
		s.mu.Lock()
		s.reorder[evt.Sequence] = evt
		s.seenIDs[evt.ID] = struct{}{}
		s.reordered++
		s.mu.Unlock()
		if err := s.store.AppendDedup(store.DedupRecord{
			EventID: evt.ID, Sequence: evt.Sequence,
			Reason: "reordered-buffered", ObservedAt: now,
		}); err != nil {
			return err
		}
		s.logger.Printf("buffered out-of-order event %s (sequence %d, expecting %d)",
			evt.ID, evt.Sequence, s.snapshotCursor()+1)
		return nil
	}

	if err := s.dispatchAndAdvance(ctx, evt); err != nil {
		return err
	}
	return s.drainReorder(ctx)
}

// classify decides under the lock whether an incoming event is new, a
// duplicate redelivery or an out-of-order event that must wait in the buffer.
func (s *Subscriber) classify(evt event.Event) decision {
	s.mu.Lock()
	defer s.mu.Unlock()
	if evt.Sequence <= s.lastSequence {
		return decisionDrop
	}
	if _, ok := s.seenIDs[evt.ID]; ok {
		return decisionDrop
	}
	if _, ok := s.reorder[evt.Sequence]; ok {
		return decisionDrop
	}
	if evt.Sequence != s.lastSequence+1 {
		return decisionBuffer
	}
	return decisionProcess
}

func (s *Subscriber) dispatchAndAdvance(ctx context.Context, evt event.Event) error {
	err := s.registry.Dispatch(ctx, evt)
	if err != nil {
		if !errors.Is(err, registry.ErrIncompatibleSchema) {
			return err
		}
		if rejectErr := s.reject(evt, err); rejectErr != nil {
			return rejectErr
		}
	} else {
		s.logger.Printf("processed event %s (sequence %d, schema %s)",
			evt.ID, evt.Sequence, evt.Schema)
	}
	return s.ack(evt)
}

// drainReorder processes buffered events in strict sequence order once the
// missing predecessor has been acknowledged.
func (s *Subscriber) drainReorder(ctx context.Context) error {
	for {
		if err := s.waitIfPaused(ctx); err != nil {
			return err
		}
		s.mu.Lock()
		next := s.lastSequence + 1
		evt, ok := s.reorder[next]
		s.mu.Unlock()
		if !ok {
			return nil
		}
		if err := s.dispatchAndAdvance(ctx, evt); err != nil {
			return err
		}
		s.mu.Lock()
		delete(s.reorder, next)
		s.mu.Unlock()
	}
}

func (s *Subscriber) reject(evt event.Event, cause error) error {
	s.mu.Lock()
	s.rejected++
	s.mu.Unlock()
	s.logger.Printf("dead-lettered incompatible event %s (sequence %d, schema %s): %v",
		evt.ID, evt.Sequence, evt.Schema, cause)
	return s.store.AppendRejected(store.RejectedRecord{
		Event: evt, Reason: cause.Error(), RejectedAt: time.Now().UTC(),
	})
}

// ack archives the last confirmed event to cursor.json and records the
// deduplication decision in dedup.json.
func (s *Subscriber) ack(evt event.Event) error {
	now := time.Now().UTC()
	s.mu.Lock()
	s.lastSequence = evt.Sequence
	s.lastEventID = evt.ID
	s.lastAckedAt = now
	s.processed++
	s.seenIDs[evt.ID] = struct{}{}
	cursor := s.lastSequence
	s.mu.Unlock()

	if err := s.store.SaveCursor(store.CursorRecord{
		LastSequence: evt.Sequence,
		LastEventID:  evt.ID,
		LastSchema:   evt.Schema,
		LastType:     evt.Type,
		LastAckedAt:  now,
		LastEvent:    &evt,
	}); err != nil {
		return err
	}
	if err := s.store.AppendDedup(store.DedupRecord{
		EventID: evt.ID, Sequence: evt.Sequence,
		Reason: "processed", ObservedAt: now,
	}); err != nil {
		return err
	}
	s.refreshStateAfterAck(cursor)
	return nil
}
