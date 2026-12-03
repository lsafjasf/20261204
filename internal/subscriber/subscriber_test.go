package subscriber

import (
	"context"
	"io"
	"log"
	"path/filepath"
	"testing"
	"time"

	"eventsub/internal/event"
	"eventsub/internal/mocksource"
	"eventsub/internal/registry"
	"eventsub/internal/store"
)

type recordingHandler struct {
	schema string
	got    chan event.Event
}

func (h *recordingHandler) Schema() string { return h.schema }

func (h *recordingHandler) Handle(_ context.Context, evt event.Event) error {
	h.got <- evt
	return nil
}

func newTestEvent(seq int64, id, schema string) event.Event {
	return event.Event{ID: id, Sequence: seq, Schema: schema, Type: "test", EmittedAt: time.Now().UTC()}
}

func testLog() []event.Event {
	return []event.Event{
		newTestEvent(1, "evt-1", "thing/v1"),
		newTestEvent(2, "evt-2", "thing/v1"),
		newTestEvent(3, "evt-3", "thing/v1"),
		newTestEvent(4, "evt-4", "thing/v2"), // incompatible: only v1 registered
		newTestEvent(5, "evt-5", "thing/v1"),
	}
}

func newTestSubscriber(t *testing.T, eventLog []event.Event, script []mocksource.Outcome) (*Subscriber, *recordingHandler, *mocksource.Source, *store.Store, context.CancelFunc) {
	t.Helper()
	source := mocksource.New(eventLog, script)
	reg := registry.New()
	handler := &recordingHandler{schema: "thing/v1", got: make(chan event.Event, 16)}
	if err := reg.Register(handler); err != nil {
		t.Fatalf("register handler: %v", err)
	}
	st, err := store.New(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	sub, err := New(source, reg, st, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = sub.Run(ctx) }()
	return sub, handler, source, st, cancel
}

func waitFor(t *testing.T, cond func(Status) bool, sub *Subscriber) Status {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		status := sub.Snapshot()
		if cond(status) {
			return status
		}
		time.Sleep(5 * time.Millisecond)
	}
	status := sub.Snapshot()
	t.Fatalf("condition not met before timeout; status=%+v", status)
	return status
}

func TestDedupOutOfOrderAndIncompatibleSchema(t *testing.T) {
	// Script: seq2 first (out of order, buffered), then seq1 (unblocks both),
	// then seq1 again (duplicate redelivery), then seq5 again (duplicate of
	// an event replayed from the log as well).
	script := []mocksource.Outcome{
		{EventPosition: 2},
		{EventPosition: 1},
		{EventPosition: 1},
		{EventPosition: 3},
		{EventPosition: 4}, // v2 message, must be dead-lettered
		{EventPosition: 5},
		{EventPosition: 5},
		{EventPosition: 2}, // already processed: dedup by event ID
	}
	sub, handler, _, st, cancel := newTestSubscriber(t, testLog(), script)
	defer cancel()

	status := waitFor(t, func(s Status) bool { return s.ProcessedCount == 5 }, sub)

	// Strict in-order processing despite the reordered delivery.
	wantOrder := []string{"evt-1", "evt-2", "evt-3", "evt-5"} // evt-4 is v2 and gets dead-lettered
	for i, want := range wantOrder {
		select {
		case evt := <-handler.got:
			// evt-4 uses thing/v2 and must never reach the v1 handler.
			if evt.ID == "evt-4" {
				t.Fatal("incompatible v2 event was consumed by the v1 handler")
			}
			if evt.ID != want {
				t.Fatalf("position %d: got %s, want %s", i, evt.ID, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timeout waiting for event %d (%s)", i, want)
		}
	}

	if status.DuplicateCount != 3 {
		t.Fatalf("duplicate count = %d, want 3 (seq1 redelivery + seq5 redelivery + seen-ID repeat)",
			status.DuplicateCount)
	}
	if status.ReorderedBuffered != 1 || status.BufferedCount != 0 {
		t.Fatalf("reorder stats = buffered %d / remaining %d, want 1 / 0",
			status.ReorderedBuffered, status.BufferedCount)
	}
	if status.RejectedCount != 1 {
		t.Fatalf("rejected count = %d, want 1", status.RejectedCount)
	}

	cursor, err := st.LoadCursor()
	if err != nil {
		t.Fatal(err)
	}
	if cursor.LastSequence != 5 || cursor.LastEventID != "evt-5" {
		t.Fatalf("cursor = seq %d event %s, want 5/evt-5", cursor.LastSequence, cursor.LastEventID)
	}
	dedup, err := st.LoadDedup()
	if err != nil {
		t.Fatal(err)
	}
	reasons := map[string]int{}
	for _, record := range dedup {
		reasons[record.Reason]++
	}
	if reasons["duplicate"] != 3 || reasons["reordered-buffered"] != 1 || reasons["processed"] != 5 {
		t.Fatalf("dedup ledger reason counts = %v", reasons)
	}
	rejected, err := st.LoadRejected()
	if err != nil {
		t.Fatal(err)
	}
	if len(rejected) != 1 || rejected[0].Event.ID != "evt-4" {
		t.Fatalf("rejected ledger = %+v", rejected)
	}
}

func TestResumeFromCursorAfterDisconnect(t *testing.T) {
	// Deliver the first three events, force a disconnect, then script two
	// redeliveries after reconnect. The reconnect replays seq4/seq5 from the
	// archived cursor and the scripted seq3/seq4 repeats must be deduplicated.
	script := []mocksource.Outcome{
		{EventPosition: 1},
		{EventPosition: 2},
		{EventPosition: 3},
		{EventPosition: 0},
		{EventPosition: 3},
		{EventPosition: 4},
	}
	sub, handler, source, st, cancel := newTestSubscriber(t, testLog(), script)
	defer cancel()

	waitFor(t, func(s Status) bool { return s.LastSequence == 3 }, sub)

	cursorBefore, err := st.LoadCursor()
	if err != nil {
		t.Fatal(err)
	}

	source.SimulateDisconnect()
	status := waitFor(t, func(s Status) bool { return s.Reconnects >= 1 && s.Recovery != nil }, sub)

	if status.Recovery.FromSequence != cursorBefore.LastSequence {
		t.Fatalf("recovery from seq %d, want %d",
			status.Recovery.FromSequence, cursorBefore.LastSequence)
	}
	if status.Recovery.FromEventID != "evt-3" {
		t.Fatalf("recovery info = %+v", status.Recovery)
	}

	// After replay catches up, the two scripted redeliveries are duplicates.
	waitFor(t, func(s Status) bool {
		return s.DuplicateCount >= 2 && s.Recovery != nil && !s.Recovery.InProgress
	}, sub)
	status = sub.Snapshot()
	if status.LastSequence != 5 || status.Reconnects != 1 {
		t.Fatalf("after recovery: seq=%d reconnects=%d, want 5 / 1",
			status.LastSequence, status.Reconnects)
	}

	cursorAfter, err := st.LoadCursor()
	if err != nil {
		t.Fatal(err)
	}
	if cursorAfter.LastSequence != 5 {
		t.Fatalf("cursor changed after replay: %d", cursorAfter.LastSequence)
	}
	close(handler.got)
	delivered := 0
	for range handler.got {
		delivered++
	}
	if delivered != 4 {
		t.Fatalf("handler delivered %d events, want 4 (v2 dead-lettered, duplicates dropped)", delivered)
	}
}

func TestPauseStopsRecoveryAndResumeContinues(t *testing.T) {
	eventLog := []event.Event{
		newTestEvent(1, "p-1", "thing/v1"),
		newTestEvent(2, "p-2", "thing/v1"),
		newTestEvent(3, "p-3", "thing/v1"),
	}
	sub, _, _, _, cancel := newTestSubscriber(t, eventLog, nil)
	defer cancel()

	waitFor(t, func(s Status) bool { return s.ProcessedCount == 3 }, sub)

	sub.Pause()
	status := waitFor(t, func(s Status) bool { return s.State == StatePaused && s.Paused }, sub)
	if status.LastSequence != 3 {
		t.Fatalf("paused at seq %d, want 3", status.LastSequence)
	}

	sub.Resume()
	status = waitFor(t, func(s Status) bool { return s.State == StateRunning && !s.Paused }, sub)
	if status.LastSequence != 3 {
		t.Fatalf("resumed cursor = %d, want 3", status.LastSequence)
	}
}

func TestRestartRebuildsSeenIDsFromArchive(t *testing.T) {
	eventLog := testLog()
	source := mocksource.New(eventLog, nil)
	reg := registry.New()
	handler := &recordingHandler{schema: "thing/v1", got: make(chan event.Event, 16)}
	if err := reg.Register(handler); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "data")
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}

	first, err := New(source, reg, st, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = first.Run(ctx) }()
	waitFor(t, func(s Status) bool { return s.ProcessedCount == 5 }, first)
	cancel()
	time.Sleep(20 * time.Millisecond)

	// New process: same archive directory, brand new in-memory state. The
	// scripted redelivery must be dropped as a duplicate thanks to the
	// rebuilt seen-ID set and the archived cursor.
	sourceTwo := mocksource.New(eventLog, []mocksource.Outcome{{EventPosition: 1}})
	second, err := New(sourceTwo, reg, st, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	ctxTwo, cancelTwo := context.WithCancel(context.Background())
	defer cancelTwo()
	go func() { _ = second.Run(ctxTwo) }()

	status := waitFor(t, func(s Status) bool { return s.DuplicateCount >= 1 }, second)
	if status.LastSequence != 5 {
		t.Fatalf("restart cursor = %d, want archived 5", status.LastSequence)
	}
}

func TestIdleDisconnectRecoversToRunning(t *testing.T) {
	eventLog := []event.Event{
		newTestEvent(1, "idle-1", "thing/v1"),
		newTestEvent(2, "idle-2", "thing/v1"),
	}
	sub, _, source, _, cancel := newTestSubscriber(t, eventLog, nil)
	defer cancel()

	waitFor(t, func(s Status) bool { return s.LastSequence == 2 }, sub)

	source.SimulateDisconnect()
	status := waitFor(t, func(s Status) bool { return s.Reconnects >= 1 }, sub)
	if status.Recovery == nil || status.Recovery.FromSequence != 2 {
		t.Fatalf("recovery record = %+v, want resume from sequence 2", status.Recovery)
	}

	// With no events behind the high-water mark, recovery must finish on its
	// own instead of leaving the subscriber stuck in catching-up.
	status = waitFor(t, func(s Status) bool {
		return s.State == StateRunning && s.Recovery != nil && !s.Recovery.InProgress
	}, sub)
	if status.LastSequence != 2 {
		t.Fatalf("cursor after idle reconnect = %d, want 2", status.LastSequence)
	}
}
