package mocksource

import (
	"context"
	"errors"
	"testing"
	"time"

	"eventsub/internal/event"
)

func sampleLog() []event.Event {
	return []event.Event{
		{ID: "a", Sequence: 1, Schema: "x/v1"},
		{ID: "b", Sequence: 2, Schema: "x/v1"},
		{ID: "c", Sequence: 3, Schema: "x/v1"},
	}
}

func drain(t *testing.T, events <-chan event.Event, errs <-chan error, want int) ([]event.Event, error) {
	t.Helper()
	var got []event.Event
	for len(got) < want {
		select {
		case evt, ok := <-events:
			if !ok {
				return got, errors.New("event channel closed early")
			}
			got = append(got, evt)
		case err := <-errs:
			return got, err
		case <-time.After(2 * time.Second):
			t.Fatalf("drain timeout after %d of %d events", len(got), want)
		}
	}
	return got, nil
}

func TestScriptedReorderAndDuplicate(t *testing.T) {
	source := New(sampleLog(), []Outcome{
		{EventPosition: 2},
		{EventPosition: 1},
		{EventPosition: 1},
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events, errs, err := source.Subscribe(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	got, err := drain(t, events, errs, 3)
	if err != nil {
		t.Fatalf("unexpected stream error: %v", err)
	}
	wantIDs := []string{"b", "a", "a"}
	if len(got) != len(wantIDs) {
		t.Fatalf("got %d events, want %d", len(got), len(wantIDs))
	}
	for i, want := range wantIDs {
		if got[i].ID != want {
			t.Fatalf("position %d: got %s, want %s", i, got[i].ID, want)
		}
	}
}

func TestReconnectReplaysFromCursor(t *testing.T) {
	source := New(sampleLog(), []Outcome{
		{EventPosition: 1},
		{EventPosition: 0},
		{EventPosition: 2},
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	events, errs, err := source.Subscribe(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	got, err := drain(t, events, errs, 1)
	if err != nil {
		t.Fatalf("first stream delivery: %v", err)
	}
	select {
	case err = <-errs:
	case <-time.After(2 * time.Second):
		t.Fatal("missing disconnect error")
	}
	if !errors.Is(err, ErrDisconnected) || len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("first stream: events=%v err=%v", got, err)
	}
	source.Release()

	events, errs, err = source.Subscribe(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	got, err = drain(t, events, errs, 3)
	if err != nil {
		t.Fatalf("reconnect stream error: %v", err)
	}
	wantIDs := []string{"b", "c", "b"}
	if len(got) != len(wantIDs) {
		t.Fatalf("reconnect got %d events, want %d", len(got), len(wantIDs))
	}
	for i, want := range wantIDs {
		if got[i].ID != want {
			t.Fatalf("reconnect position %d: got %s, want %s", i, got[i].ID, want)
		}
	}
	if source.ReplayCount != 1 {
		t.Fatalf("replay count = %d, want 1", source.ReplayCount)
	}
}

func TestSimulateDisconnectDropsActiveStream(t *testing.T) {
	source := New(sampleLog(), nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events, errs, err := source.Subscribe(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	// No buffered channel space left behind the script, so the disconnected
	// deliver must fail instead of hanging.
	source.SimulateDisconnect()
	select {
	case err := <-errs:
		if !errors.Is(err, ErrDisconnected) {
			t.Fatalf("got %v, want ErrDisconnected", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("disconnect did not terminate the stream")
	}
	_ = events
}

func TestRepeatedSimulateDisconnectIsSafe(t *testing.T) {
	// Regression test: a second trigger on the same connection must not
	// panic by closing an already-closed channel.
	source := New(sampleLog(), nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, errs, err := source.Subscribe(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	source.SimulateDisconnect()
	source.SimulateDisconnect()
	source.SimulateDisconnect()
	select {
	case err := <-errs:
		if !errors.Is(err, ErrDisconnected) {
			t.Fatalf("got %v, want ErrDisconnected", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("disconnect did not terminate the stream")
	}
	source.Release()

	// A new connection gets a working disconnect channel again. Replay from
	// cursor 1 so the goroutine has events waiting to deliver.
	_, errsTwo, err := source.Subscribe(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	source.SimulateDisconnect()
	select {
	case err := <-errsTwo:
		if !errors.Is(err, ErrDisconnected) {
			t.Fatalf("reconnect got %v, want ErrDisconnected", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("reconnect disconnect did not terminate the stream")
	}
}
