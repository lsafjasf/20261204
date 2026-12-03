package main

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	s, err := NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestMergeBroadcast(t *testing.T) {
	var calls atomic.Int32
	exec := func(ctx context.Context, key Key) (Result, error) {
		calls.Add(1)
		time.Sleep(50 * time.Millisecond)
		return Result{Text: "hello"}, nil
	}
	c := NewCoalescer(exec, testStore(t))
	key := Key{Prompt: "hi", Permissions: "read", ModelVersion: "v1"}

	results := make([]string, 3)
	sources := make([]string, 3)
	var wg sync.WaitGroup
	for i := range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			src, ch := c.Join(key, "p"+string(rune('1'+i)))
			sources[i] = src
			out := <-ch
			results[i] = out.res.Text
		}()
	}
	wg.Wait()

	if got := calls.Load(); got != 1 {
		t.Fatalf("expected 1 model call, got %d", got)
	}
	for i := range results {
		if results[i] != "hello" {
			t.Fatalf("waiter %d got %q", i, results[i])
		}
		if sources[i] != sources[0] {
			t.Fatalf("waiter %d has source %q, want %q", i, sources[i], sources[0])
		}
	}
}

func TestCancelOneKeepsOthers(t *testing.T) {
	execStarted := make(chan struct{})
	exec := func(ctx context.Context, key Key) (Result, error) {
		close(execStarted)
		select {
		case <-time.After(100 * time.Millisecond):
			return Result{Text: "done"}, nil
		case <-ctx.Done():
			return Result{}, ctx.Err()
		}
	}
	c := NewCoalescer(exec, testStore(t))
	key := Key{Prompt: "hi", Permissions: "read", ModelVersion: "v1"}

	_, chA := c.Join(key, "A")
	<-execStarted
	_, chB := c.Join(key, "B")

	// A 取消，不应影响 B。
	c.Leave(key, "A", true)
	select {
	case out := <-chB:
		if out.err != nil || out.res.Text != "done" {
			t.Fatalf("B got %+v", out)
		}
	case <-time.After(time.Second):
		t.Fatal("B did not receive broadcast after A cancelled")
	}
	select {
	case <-chA:
		t.Fatal("cancelled participant A should not receive result")
	default:
	}
}

func TestDifferentKeysNotMerged(t *testing.T) {
	var calls atomic.Int32
	exec := func(ctx context.Context, key Key) (Result, error) {
		calls.Add(1)
		time.Sleep(50 * time.Millisecond)
		return Result{}, nil
	}
	c := NewCoalescer(exec, testStore(t))
	base := Key{Prompt: "hi", Permissions: "read", ModelVersion: "v1"}
	variants := []Key{
		base,
		{Prompt: "hi", Permissions: "write", ModelVersion: "v1"},
		{Prompt: "hi", Permissions: "read", ModelVersion: "v2"},
		{Prompt: "yo", Permissions: "read", ModelVersion: "v1"},
	}
	var wg sync.WaitGroup
	for i, key := range variants {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, ch := c.Join(key, "p"+string(rune('0'+i)))
			<-ch
		}()
	}
	wg.Wait()
	if got := calls.Load(); got != int32(len(variants)) {
		t.Fatalf("expected %d model calls, got %d", len(variants), got)
	}
}

func TestAllLeaveCancelsExec(t *testing.T) {
	exec := func(ctx context.Context, key Key) (Result, error) {
		<-ctx.Done()
		return Result{}, ctx.Err()
	}
	c := NewCoalescer(exec, testStore(t))
	key := Key{Prompt: "hi", Permissions: "read", ModelVersion: "v1"}

	c.Join(key, "A")
	c.Join(key, "B")
	c.Leave(key, "A", true)
	c.Leave(key, "B", true)

	deadline := time.After(time.Second)
	for {
		if len(c.Snapshot()) == 0 {
			return
		}
		select {
		case <-deadline:
			t.Fatal("exec was not cancelled after all participants left")
		case <-time.After(10 * time.Millisecond):
		}
	}
}
