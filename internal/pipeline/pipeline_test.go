package pipeline

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"contextaudit/internal/domain"
	"contextaudit/internal/snapshot"
)

const (
	extractionsPath  = "../../testdata/mock_extractions.json"
	compressionsPath = "../../testdata/mock_compressions.json"
)

func TestRunEndToEnd(t *testing.T) {
	root := t.TempDir()
	store, err := snapshot.NewStore(filepath.Join(root, "snapshots"))
	if err != nil {
		t.Fatal(err)
	}

	artifacts, err := Run(store, filepath.Join(root, "out"), extractionsPath, compressionsPath)
	if err != nil {
		t.Fatalf("pipeline run: %v", err)
	}

	for _, path := range []string{artifacts.MaskedSources, artifacts.SnapshotDiff, artifacts.CallResult, artifacts.SnapshotLog} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("expected artifact %s: %v", path, err)
		}
	}

	snaps := store.All()
	if len(snaps) != 2 {
		t.Fatalf("expected 2 snapshots, got %d", len(snaps))
	}
	if snaps[0].ID == snaps[1].ID || snaps[1].PrevID != snaps[0].ID {
		t.Fatalf("snapshot chaining broken: %+v", snaps)
	}

	var result domain.CallResult
	readJSON(t, artifacts.CallResult, &result)
	if len(result.SendOrder.Ordered) != len(snaps[1].Records) {
		t.Fatalf("send order has %d entries, want %d", len(result.SendOrder.Ordered), len(snaps[1].Records))
	}
	first := result.SendOrder.Ordered[0]
	if first.BlockID != "blk-system" || first.Priority != 100 || first.Order != 1 {
		t.Fatalf("unexpected first send entry: %+v", first)
	}
	last := result.SendOrder.Ordered[len(result.SendOrder.Ordered)-1]
	if last.Priority > first.Priority {
		t.Fatal("send order is not sorted by descending priority")
	}

	var masked []domain.MaskedSource
	readJSON(t, artifacts.MaskedSources, &masked)
	if len(masked) != 2 {
		t.Fatalf("expected 2 masked sources, got %d", len(masked))
	}
	for _, entry := range masked {
		if entry.MaskedLabel == "" || entry.RefHash == "" {
			t.Fatalf("incomplete masked entry: %+v", entry)
		}
		for _, record := range snaps[1].Records {
			if record.BlockID == entry.BlockID && record.SourceLabel != entry.MaskedLabel {
				t.Fatalf("sensitive block %s exposes raw source: %q", entry.BlockID, record.SourceLabel)
			}
		}
	}

	var snapDiff domain.SnapshotDiff
	readJSON(t, artifacts.SnapshotDiff, &snapDiff)
	foundCompressed := false
	for _, change := range snapDiff.Changes {
		if change.BlockID == "blk-history" && change.Status == "changed" {
			foundCompressed = true
		}
	}
	if !foundCompressed {
		t.Fatalf("expected changed blk-history in diff: %+v", snapDiff.Changes)
	}
}

func TestRunRejectsOverwrite(t *testing.T) {
	root := t.TempDir()
	out := filepath.Join(root, "out")

	store1, err := snapshot.NewStore(filepath.Join(root, "snapshots"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Run(store1, out, extractionsPath, compressionsPath); err != nil {
		t.Fatalf("first run: %v", err)
	}

	store2, err := snapshot.NewStore(filepath.Join(root, "snapshots"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Run(store2, out, extractionsPath, compressionsPath); err == nil {
		t.Fatal("second run must refuse to overwrite archived JSON files")
	}
}

func readJSON(t *testing.T, path string, target interface{}) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		t.Fatal(err)
	}
}
