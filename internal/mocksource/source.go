// Package mocksource is a local, in-memory stand-in for an external event
// broker. It holds an ordered event log, supports a delivery script that can
// reorder or duplicate events, simulates disconnections and replays the log
// from the subscriber's last confirmed cursor on every reconnect.
package mocksource

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"eventsub/internal/event"
)

// ErrDisconnected is delivered through the event channel when a simulated
// disconnection interrupts the stream.
var ErrDisconnected = errors.New("mock source: connection lost")

// Outcome is one step of a delivery script. Each value is either a 1-based
// position into the ordered event log (duplicates and out-of-order delivery
// are expressed by repeating or swapping positions) or zero, which forces a
// disconnection at that point in the stream.
type Outcome struct {
	EventPosition int
}

// Source is the mock external system.
type Source struct {
	mu       sync.Mutex
	log      []event.Event
	script   []Outcome
	scriptAt int

	subscribers int
	disconnect  chan struct{}

	ConnectCount int
	ReplayCount  int
}

// New builds a source from the ordered event log and the delivery script.
func New(log []event.Event, script []Outcome) *Source {
	copied := append([]event.Event(nil), log...)
	return &Source{
		log:        copied,
		script:     append([]Outcome(nil), script...),
		disconnect: make(chan struct{}),
	}
}

// Watermark is the highest sequence number present in the ordered log.
func (s *Source) Watermark() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.log) == 0 {
		return 0
	}
	return s.log[len(s.log)-1].Sequence
}

// SimulateDisconnect drops the currently active stream. It is a no-op while
// no subscriber is connected.
func (s *Source) SimulateDisconnect() {
	s.mu.Lock()
	disconnect := s.disconnect
	s.mu.Unlock()
	// Closing a nil or already-closed channel would panic; replacing the
	// field with nil makes repeated disconnect triggers safe no-ops until the
	// next Subscribe installs a fresh channel.
	if disconnect != nil {
		close(disconnect)
		s.mu.Lock()
		if s.disconnect == disconnect {
			s.disconnect = nil
		}
		s.mu.Unlock()
	}
}

// Subscribe opens a stream starting strictly after the given cursor. Events
// are delivered in two phases:
//
//   - A fresh subscription (cursor 0) with a delivery script follows the
//     script, which can reorder events, repeat them or force a disconnect.
//     Without a script the ordered log is delivered as-is.
//   - A reconnect (cursor > 0) replays the ordered log from exactly the
//     archived cursor and then continues any script steps that the previous
//     stream did not reach. Those extra deliveries model at-least-once
//     redelivery and are expected to be deduplicated by the subscriber.
func (s *Source) Subscribe(ctx context.Context, afterSequence int64) (<-chan event.Event, <-chan error, error) {
	s.mu.Lock()
	s.ConnectCount++
	s.subscribers++
	s.disconnect = make(chan struct{})
	disconnect := s.disconnect

	var replay []event.Event
	if afterSequence > 0 || len(s.script) == 0 {
		for _, evt := range s.log {
			if evt.Sequence > afterSequence {
				replay = append(replay, evt)
			}
		}
	}
	replayed := len(replay)
	if afterSequence > 0 {
		s.ReplayCount++
	}

	log := append([]event.Event(nil), s.log...)
	s.mu.Unlock()

	events := make(chan event.Event)
	errs := make(chan error, 1)

	go func() {
		defer close(events)
		defer close(errs)
		for _, evt := range replay {
			if !deliver(ctx, disconnect, events, evt) {
				errs <- fmt.Errorf("%w at sequence %d (replaying %d missed events)",
					ErrDisconnected, evt.Sequence, replayed)
				return
			}
		}
		for {
			step, ok := s.nextStep()
			if !ok {
				break
			}
			if step.EventPosition <= 0 {
				errs <- ErrDisconnected
				return
			}
			if step.EventPosition > len(log) {
				errs <- fmt.Errorf("mock source: script position %d out of range (log has %d events)",
					step.EventPosition, len(log))
				return
			}
			if !deliver(ctx, disconnect, events, log[step.EventPosition-1]) {
				errs <- fmt.Errorf("%w at scripted event position %d",
					ErrDisconnected, step.EventPosition)
				return
			}
		}
		// All known events are delivered, but the stream stays open so that
		// a later SimulateDisconnect is still observed by the subscriber
		// (idle-stream keep-alive until the context is canceled).
		select {
		case <-disconnect:
			errs <- fmt.Errorf("%w while idle at high-water mark %d",
				ErrDisconnected, s.Watermark())
		case <-ctx.Done():
		}
	}()

	return events, errs, nil
}

// nextStep returns the next scripted delivery and advances the shared script
// position, so a reconnect continues after the step that disconnected.
func (s *Source) nextStep() (Outcome, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scriptAt >= len(s.script) {
		return Outcome{}, false
	}
	step := s.script[s.scriptAt]
	s.scriptAt++
	return step, true
}

// Release marks a stream as finished so later SimulateDisconnect calls target
// the next connection instead of a stale one.
func (s *Source) Release() {
	s.mu.Lock()
	if s.subscribers > 0 {
		s.subscribers--
	}
	s.mu.Unlock()
}

func deliver(ctx context.Context, disconnect <-chan struct{}, out chan<- event.Event, evt event.Event) bool {
	select {
	case out <- evt:
		return true
	case <-disconnect:
		return false
	case <-ctx.Done():
		return false
	}
}
