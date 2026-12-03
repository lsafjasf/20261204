package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"wfupgrade/internal/types"
)

func TestSnapshotIsImmutableAndHistoryIsAppendOnly(t *testing.T) {
	dir := t.TempDir()
	dataStore, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}

	definition := types.Definition{
		ID: "wf", Version: 1, Name: "WF", CreatedAt: time.Now().UTC(),
		Nodes: []types.Node{{ID: "n1", Type: "notify", Name: "N1"}},
	}
	if err := dataStore.SaveDefinition(definition); err != nil {
		t.Fatal(err)
	}

	definition.Name = "tampered"
	err = dataStore.SaveDefinition(definition)
	if !errors.Is(err, ErrSnapshotExists) {
		t.Fatalf("re-save error = %v, want ErrSnapshotExists", err)
	}

	first, err := dataStore.AppendHistory(types.HistoryEvent{Type: types.EventNodeStarted})
	if err != nil {
		t.Fatal(err)
	}
	second, err := dataStore.AppendHistory(types.HistoryEvent{Type: types.EventNodeSucceeded})
	if err != nil {
		t.Fatal(err)
	}
	if first.Seq != 1 || second.Seq != 2 {
		t.Fatalf("sequences = %d, %d, want 1, 2", first.Seq, second.Seq)
	}

	historyPath := filepath.Join(dir, "history.jsonl")
	before, err := os.Stat(historyPath)
	if err != nil {
		t.Fatal(err)
	}

	// Reopen: snapshots, queue and history sequence all survive a restart.
	reopened, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := reopened.LatestVersion("wf"); !ok || got != 1 {
		t.Fatalf("latest version after reopen = %d (%v)", got, ok)
	}
	events, err := reopened.ReadHistory()
	if err != nil || len(events) != 2 || events[1].Seq != 2 {
		t.Fatalf("history after reopen = %+v, err=%v", events, err)
	}

	third, err := reopened.AppendHistory(types.HistoryEvent{Type: types.EventInstanceCompleted})
	if err != nil {
		t.Fatal(err)
	}
	if third.Seq != 3 {
		t.Fatalf("post-restart sequence = %d, want 3", third.Seq)
	}
	after, err := os.Stat(historyPath)
	if err != nil {
		t.Fatal(err)
	}
	if after.Size() <= before.Size() {
		t.Fatal("history file must only grow")
	}
}
