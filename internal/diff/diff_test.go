package diff

import (
	"testing"

	"contextaudit/internal/domain"
)

func TestSnapshots(t *testing.T) {
	from := domain.Snapshot{
		ID: "from",
		Records: []domain.BlockRecord{
			{Sequence: 1, BlockID: "a", Priority: 10, Tokens: 5, Version: 1, SourceLabel: "ref/a", ContentHash: "h1"},
			{Sequence: 2, BlockID: "b", Priority: 20, Tokens: 9, Version: 1, SourceLabel: "ref/b", ContentHash: "h2"},
		},
	}
	to := domain.Snapshot{
		ID: "to",
		Records: []domain.BlockRecord{
			{Sequence: 1, BlockID: "a", Priority: 10, Tokens: 3, Version: 2, SourceLabel: "ref/a", ContentHash: "h1-new"},
			{Sequence: 2, BlockID: "c", Priority: 40, Tokens: 1, Version: 1, SourceLabel: "ref/c", ContentHash: "h3"},
		},
	}

	result := Snapshots(from, to)
	if result.FromSnapshot != "from" || result.ToSnapshot != "to" {
		t.Fatalf("unexpected snapshot ids: %+v", result)
	}

	byID := map[string]domain.BlockChange{}
	for _, change := range result.Changes {
		byID[change.BlockID] = change
	}

	if byID["b"].Status != "removed" {
		t.Fatalf("block b status = %q, want removed", byID["b"].Status)
	}
	if byID["c"].Status != "added" {
		t.Fatalf("block c status = %q, want added", byID["c"].Status)
	}
	a := byID["a"]
	if a.Status != "changed" {
		t.Fatalf("block a status = %q, want changed", a.Status)
	}
	fields := map[string]bool{}
	for _, fieldChange := range a.Changes {
		fields[fieldChange.Field] = true
	}
	for _, want := range []string{"tokens", "version", "content_hash"} {
		if !fields[want] {
			t.Fatalf("missing field change %q in %v", want, a.Changes)
		}
	}
}

func TestSnapshotsAllUnchanged(t *testing.T) {
	records := []domain.BlockRecord{{BlockID: "a", Priority: 1, Tokens: 1, Version: 1, SourceLabel: "x", ContentHash: "y"}}
	result := Snapshots(
		domain.Snapshot{ID: "f", Records: records},
		domain.Snapshot{ID: "t", Records: records},
	)
	if len(result.Changes) != 1 || result.Changes[0].Status != "unchanged" {
		t.Fatalf("expected one unchanged entry, got %+v", result.Changes)
	}
}
