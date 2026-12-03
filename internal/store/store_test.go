package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCursorRoundTrip(t *testing.T) {
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	record := CursorRecord{
		LastSequence: 9, LastEventID: "evt-9", LastSchema: "x/v1",
		LastAckedAt: time.Now().UTC(),
	}
	if err := st.SaveCursor(record); err != nil {
		t.Fatal(err)
	}
	loaded, err := st.LoadCursor()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.LastSequence != 9 || loaded.LastEventID != "evt-9" {
		t.Fatalf("cursor round trip mismatch: %+v", loaded)
	}
}

func TestLedgersAppendAndDefaults(t *testing.T) {
	dir := t.TempDir()
	st, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}

	if records, err := st.LoadDedup(); err != nil || len(records) != 0 {
		t.Fatalf("fresh dedup ledger = %v, %v", records, err)
	}

	if err := st.AppendDedup(DedupRecord{EventID: "e1", Sequence: 1, Reason: "processed", ObservedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendDedup(DedupRecord{EventID: "e1", Sequence: 1, Reason: "duplicate", ObservedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	records, err := st.LoadDedup()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[1].Reason != "duplicate" {
		t.Fatalf("dedup append mismatch: %+v", records)
	}

	if _, err := os.Stat(filepath.Join(dir, "dedup.json")); err != nil {
		t.Fatalf("dedup.json not archived: %v", err)
	}
}

func TestNoTempFilesLeftBehind(t *testing.T) {
	dir := t.TempDir()
	st, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveCursor(CursorRecord{LastSequence: 1}); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) == ".tmp" || filepath.HasPrefix(entry.Name(), "cursor.json.tmp-") {
			t.Fatalf("temporary file left behind: %s", entry.Name())
		}
	}
}
