package service

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"docchunker/internal/docchunker"
	"docchunker/internal/evidence"
	"docchunker/internal/store"
)

const source = "# Title\n\nFirst sentence. Second sentence, with a clause:\ncontinuation text.\n\n" +
	"| A | B |\n| --- | --- |\n| 1 | 2 |\n\n" +
	"```go\nprintln(1)\n```\n\n[^1]: note text.\n\nFinal sentence here."

func newTestService(t *testing.T) (*Service, *store.ProjectState) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "proj")
	st := store.New(dir)
	svc := New(st, evidence.NewMockProvider())
	state, err := svc.Initialize("doc.md", source)
	if err != nil {
		t.Fatal(err)
	}
	return svc, state
}

func TestEvidenceKeepsNeighborCoordinates(t *testing.T) {
	_, state := newTestService(t)
	if len(state.Evidence) == 0 {
		t.Fatal("expected mock evidence candidates")
	}
	for _, e := range state.Evidence {
		if e.PrevSentence == "" || e.NextSentence == "" {
			t.Fatalf("evidence %s missing neighbor sentences", e.ID)
		}
		if e.PrevSpan.End.Offset <= e.PrevSpan.Start.Offset {
			t.Fatalf("evidence %s has invalid previous span", e.ID)
		}
	}
}

func TestConfirmedBoundaryBlocksCorrection(t *testing.T) {
	svc, state := newTestService(t)
	target := state.Blocks[0]
	if _, err := svc.Confirm(target.ID, "start"); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Correct(target.ID, target.Span.Start.Offset+1, target.Span.End.Offset, "move")
	if !errors.Is(err, store.ErrConfirmed) {
		t.Fatalf("want ErrConfirmed, got %v", err)
	}
}

func TestCorrectionRetainsOriginalCoordinates(t *testing.T) {
	svc, state := newTestService(t)
	block := state.Blocks[0]
	newEnd := block.Span.End.Offset + 2
	corr, err := svc.Correct(block.ID, block.Span.Start.Offset, newEnd, "extend")
	if err != nil {
		t.Fatal(err)
	}
	if corr.OldBoundary.End.Offset != block.Span.End.Offset {
		t.Fatal("original coordinates must be retained in OldBoundary")
	}
	reloaded, err := svc.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Corrections[0].NewBoundary.End.Offset != newEnd {
		t.Fatal("new boundary not persisted")
	}
}

func TestResegmentOnlyReplacesAffectedBlocks(t *testing.T) {
	svc, state := newTestService(t)
	doc := docchunker.NewDocument("doc.md", source)

	// Confirm the start boundary of the first block and then resegment.
	first := state.Blocks[0]
	if _, err := svc.Confirm(first.ID, "start"); err != nil {
		t.Fatal(err)
	}

	rebuilt, err := svc.Resegment(0, len(source))
	if err != nil {
		t.Fatal(err)
	}
	pinned := map[int]bool{}
	for _, b := range rebuilt.Boundaries {
		pinned[b.Offset] = true
	}
	for _, b := range rebuilt.Blocks {
		for off := range pinned {
			if off > b.Span.Start.Offset && off < b.Span.End.Offset {
				t.Fatalf("block %s straddles confirmed offset %d", b.ID, off)
			}
		}
		if source[b.Span.Start.Offset:b.Span.End.Offset] != b.Text {
			t.Fatalf("block %s lost coordinate integrity", b.ID)
		}
	}
	if !docchunker.Verify(doc, rebuilt.Blocks).OK {
		t.Fatal("rebuilt blocks must verify")
	}
}

func TestReplayByBlock(t *testing.T) {
	svc, state := newTestService(t)
	block := state.Blocks[0]
	if _, err := svc.Correct(block.ID, block.Span.Start.Offset, block.Span.End.Offset+1, "x"); err != nil {
		t.Fatal(err)
	}
	// Re-segmentation resets blocks, then replay must reapply the fix.
	if _, err := svc.Resegment(0, len(source)); err != nil {
		t.Fatal(err)
	}
	replayed, err := svc.Replay(block.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(replayed) != 1 {
		t.Fatalf("want 1 replayed correction, got %d", len(replayed))
	}

	// JSON artifacts must exist on disk.
	for _, name := range []string{"blocks.json", "boundaries.json", "corrections.json", "evidence.json"} {
		if _, err := os.Stat(filepath.Join(svc.store.Dir(), name)); err != nil {
			t.Fatalf("artifact %s missing: %v", name, err)
		}
	}
}
