package sync

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"knowledge-freshness/internal/mock"
	"knowledge-freshness/internal/model"
	"knowledge-freshness/internal/store"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time { return c.t }

func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTestManager(t *testing.T) (*Manager, *mock.Registry, *store.Store, *fakeClock) {
	t.Helper()
	clock := &fakeClock{t: time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)}
	st, err := store.New(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	registry := mock.NewRegistry()
	manager := NewManager(st, registry, clock)
	return manager, registry, st, clock
}

func seedSource(t *testing.T, m *Manager, r *mock.Registry) {
	t.Helper()
	if _, err := m.AddSource("wiki", "百科", 30*time.Second, 90*time.Second); err != nil {
		t.Fatalf("add source: %v", err)
	}
	now := m.Now()
	r.Seed("wiki", []model.Document{
		{ID: "d1", SourceID: "wiki", Title: "文档一", Content: "v1", Hash: model.HashContent("v1"), UpdatedAt: now},
		{ID: "d2", SourceID: "wiki", Title: "文档二", Content: "v2", Hash: model.HashContent("v2"), UpdatedAt: now},
	})
	task, err := m.TriggerSync("wiki", "scheduled")
	if err != nil {
		t.Fatalf("trigger: %v", err)
	}
	m.RunTask(context.Background(), task)
}

func TestInitialSyncIndexesRemoteDocuments(t *testing.T) {
	m, registry, st, _ := newTestManager(t)
	seedSource(t, m, registry)

	state := st.Snapshot()
	if len(state.Documents) != 2 {
		t.Fatalf("expected 2 indexed documents, got %d", len(state.Documents))
	}
	src := state.Sources[0]
	if src.Status != model.StatusFresh || src.LastSuccessAt == nil {
		t.Fatalf("source should be fresh with last success time, got %+v", src)
	}
	if src.LastTaskID != 1 {
		t.Fatalf("expected sequential task id 1, got %d", src.LastTaskID)
	}
}

func TestFailureKeepsExistingIndexAndMarksStale(t *testing.T) {
	m, registry, st, clock := newTestManager(t)
	seedSource(t, m, registry)

	registry.FailNext("wiki", 1, "upstream timeout")
	clock.advance(120 * time.Second)
	failedTask, err := m.TriggerSync("wiki", "manual")
	if err != nil {
		t.Fatalf("trigger failed task: %v", err)
	}
	m.RunTask(context.Background(), failedTask)

	state := st.Snapshot()
	if len(state.Documents) != 2 {
		t.Fatalf("failure must not delete the index, got %d docs", len(state.Documents))
	}
	last := state.Tasks[len(state.Tasks)-1]
	if last.Success {
		t.Fatal("expected the task to be recorded as failed")
	}

	m.RefreshFreshness()
	state = st.Snapshot()
	src := state.Sources[0]
	if src.Status != model.StatusStale {
		t.Fatalf("expected stale after threshold, got %s", src.Status)
	}
	if src.LastSuccessAt == nil {
		t.Fatal("last successful sync time must still be displayed after failure")
	}
}

func TestRecoveryBackfillsOnlyAddedAndChanged(t *testing.T) {
	m, registry, st, clock := newTestManager(t)
	seedSource(t, m, registry)

	registry.FailNext("wiki", 1, "upstream timeout")
	failed, _ := m.TriggerSync("wiki", "manual")
	m.RunTask(context.Background(), failed)

	now := clock.Now()
	registry.UpsertDoc("wiki", model.Document{ID: "d1", SourceID: "wiki", Title: "文档一", Content: "v1-updated", UpdatedAt: now})
	registry.UpsertDoc("wiki", model.Document{ID: "d3", SourceID: "wiki", Title: "文档三", Content: "brand new", UpdatedAt: now})

	recovered, err := m.TriggerSync("wiki", "manual")
	if err != nil {
		t.Fatalf("trigger recovery: %v", err)
	}
	m.RunTask(context.Background(), recovered)

	state := st.Snapshot()
	if len(state.Documents) != 3 {
		t.Fatalf("expected one added document, got %d", len(state.Documents))
	}
	var updated *model.Document
	for _, doc := range state.Documents {
		if doc.ID == "d1" {
			updated = doc
		}
	}
	if updated == nil || updated.Hash != model.HashContent("v1-updated") {
		t.Fatal("changed document was not re-indexed during recovery")
	}
	last := state.Tasks[len(state.Tasks)-1]
	if !last.Success || last.Applied != 2 || last.ChangeCount != 2 {
		t.Fatalf("expected 2 incremental backfills, got %+v", last)
	}
	var pending int
	for _, inc := range state.Incremental {
		if inc.Status == model.IncrementPending {
			pending++
		}
	}
	if pending != 0 {
		t.Fatalf("added/changed incremental tasks should be applied, %d pending", pending)
	}
}

func TestDeletionDoesNotDropIndexedDocument(t *testing.T) {
	m, registry, st, _ := newTestManager(t)
	seedSource(t, m, registry)

	registry.RemoveDoc("wiki", "d2")
	task, _ := m.TriggerSync("wiki", "manual")
	m.RunTask(context.Background(), task)

	state := st.Snapshot()
	if len(state.Documents) != 2 {
		t.Fatalf("index must retain remotely deleted doc, got %d", len(state.Documents))
	}
	var found bool
	for _, inc := range state.Incremental {
		if inc.DocID == "d2" && inc.Status == model.IncrementSkipped {
			found = true
		}
	}
	if !found {
		t.Fatal("deletion should be recorded as a skipped incremental task")
	}
	for _, affected := range st.Snapshot().Affected {
		if affected.DocID == "d2" && affected.ResolvedAt != nil {
			t.Fatal("deletion awaiting confirmation must keep the affected document open")
		}
	}
}

func TestStaleMarkingIncludesReasonAndLastSuccess(t *testing.T) {
	m, registry, st, clock := newTestManager(t)
	seedSource(t, m, registry)

	clock.advance(91 * time.Second)
	m.RefreshFreshness()

	src := st.Snapshot().Sources[0]
	if src.Status != model.StatusStale {
		t.Fatalf("expected stale, got %s", src.Status)
	}
	if src.StaleReason == "" || src.LastSuccessAt == nil {
		t.Fatalf("stale source must expose reason and last success time: %+v", src)
	}

	clock.advance(time.Second)
	task, err := m.TriggerSync("wiki", "manual")
	if err != nil {
		t.Fatal(err)
	}
	m.RunTask(context.Background(), task)
	src = st.Snapshot().Sources[0]
	if src.Status != model.StatusFresh {
		t.Fatalf("successful sync should restore fresh status, got %s", src.Status)
	}
}

func TestConcurrentTriggerReturnsBusy(t *testing.T) {
	m, registry, _, _ := newTestManager(t)
	seedSource(t, m, registry)

	registry.FailNext("wiki", 1, "hold")
	first, err := m.TriggerSync("wiki", "manual")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.TriggerSync("wiki", "manual"); !errors.Is(err, ErrBusy) {
		t.Fatalf("expected ErrBusy, got %v", err)
	}
	m.RunTask(context.Background(), first)
}
