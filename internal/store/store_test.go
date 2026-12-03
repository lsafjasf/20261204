package store_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lsafjasf/20261204/licenseaudit/internal/model"
	"github.com/lsafjasf/20261204/licenseaudit/internal/store"
)

func TestWriteJSONAtomicRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "state.json")
	want := model.ConflictLedger{Version: 1, UpdatedAt: time.Now().UTC(), Conflicts: []model.ConflictRecord{{ID: "CF-0001"}}}
	if err := store.WriteJSONAtomic(path, &want); err != nil {
		t.Fatal(err)
	}
	var got model.ConflictLedger
	if err := store.ReadJSON(path, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Conflicts) != 1 || got.Conflicts[0].ID != "CF-0001" {
		t.Fatalf("round trip mismatch: %+v", got.Conflicts)
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Fatalf("atomic write should leave no temp files, got %d entries", len(entries))
	}
}

func TestLedgersMissingFileReturnEmpty(t *testing.T) {
	st := store.New(t.TempDir())
	conflicts, err := st.LoadConflicts()
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts.Conflicts) != 0 {
		t.Fatal("expected empty conflict ledger")
	}
	exports, err := st.LoadExports()
	if err != nil {
		t.Fatal(err)
	}
	if len(exports.Exports) != 0 {
		t.Fatal("expected empty export ledger")
	}
}

func TestConflictLedgerPersistsHistorySnapshots(t *testing.T) {
	root := t.TempDir()
	st := store.New(root)
	now := time.Date(2026, 12, 4, 2, 0, 0, 0, time.UTC)
	rec := model.ConflictRecord{
		ID: "CF-0001", CitationID: "CIT-01", Status: model.ConflictOpen,
		ProcessingStatus: model.ProcPending, CreatedAt: now, UpdatedAt: now,
		History: []model.ConflictHistoryEntry{{
			Seq: 1, At: now, Action: "audit.detected", ToStatus: model.ConflictOpen,
			ToProcessing: model.ProcPending, Snapshot: model.ConflictSnapshot{ID: "CF-0001", Status: model.ConflictOpen},
		}},
	}
	ledger := &model.ConflictLedger{UpdatedAt: now, Conflicts: []model.ConflictRecord{rec}}
	if err := st.SaveConflicts(ledger); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(st.ConflictsPath())
	if err != nil {
		t.Fatal(err)
	}
	var onDisk map[string]any
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatal(err)
	}
	if _, ok := onDisk["conflicts"]; !ok {
		t.Fatal("conflicts.json must contain conflicts key")
	}
	reloaded, err := st.LoadConflicts()
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Conflicts[0].History) != 1 || reloaded.Conflicts[0].History[0].Snapshot.ID != "CF-0001" {
		t.Fatal("history snapshot was not persisted")
	}
}

func TestExportArtifactWriteAndRead(t *testing.T) {
	st := store.New(t.TempDir())
	path, err := st.WriteExportArtifact("license-audit-EXP-0001.json", []byte(`{"ok":true}`))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "license-audit-EXP-0001.json" {
		t.Fatalf("unexpected path %s", path)
	}
	data, err := st.ReadExportArtifact("license-audit-EXP-0001.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"ok":true}` {
		t.Fatalf("unexpected data %q", data)
	}
	if _, err := st.ReadExportArtifact("../escape.json"); err == nil {
		t.Fatal("path traversal via Base should be neutralized")
	}
}
