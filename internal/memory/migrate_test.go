package memory

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPreviewMatchesGoldenScenario(t *testing.T) {
	svc, _ := newTestService(t)
	if err := SeedPilotScenario(svc); err != nil {
		t.Fatal(err)
	}
	p, err := svc.PlanMigration()
	if err != nil {
		t.Fatal(err)
	}
	if p.Total != 8 || p.Insert != 5 || p.Unchanged != 0 ||
		p.ConflictMemories != 2 || p.ConflictFields != 3 || p.SkippedDeleted != 1 {
		t.Fatalf("preview counts wrong: %+v", p)
	}
	if p.SnapshotID != legacySnapshotID {
		t.Fatalf("snapshot id = %q", p.SnapshotID)
	}
}

func TestMigrationConflictReviewAndVersionedArchives(t *testing.T) {
	svc, dir := newTestService(t)
	if err := SeedPilotScenario(svc); err != nil {
		t.Fatal(err)
	}
	run1, err := svc.RunMigration()
	if err != nil {
		t.Fatal(err)
	}
	if run1.Status != "completed" || run1.Inserted != 5 || run1.ConflictFieldCount != 3 {
		t.Fatalf("run1 summary wrong: %+v", run1)
	}
	if len(run1.SkippedDeleted) != 1 || run1.SkippedDeleted[0].MemoryID != "mem_legacy_leg_008" {
		t.Fatalf("skipped = %+v", run1.SkippedDeleted)
	}

	// Versioned JSON archives exist with the required format/version markers.
	assertFileExists(t, filepath.Join(dir, run1.ConflictArchiveFile))
	assertFileExists(t, filepath.Join(dir, run1.RollbackSnapshotFile))
	assertFileExists(t, filepath.Join(dir, "archive", "runs", run1.ID+".json"))
	var archive ConflictArchive
	if err := svc.Store().ReadJSON(run1.ConflictArchiveFile, &archive); err != nil {
		t.Fatalf("read conflict archive: %v", err)
	}
	if archive.Format != "lt-conflict-archive" || archive.Version != "v2" || archive.RunID != run1.ID {
		t.Fatalf("conflict archive header wrong: %+v", archive)
	}
	var rb RollbackSnapshot
	if err := svc.Store().ReadJSON(run1.RollbackSnapshotFile, &rb); err != nil {
		t.Fatalf("read rollback snapshot: %v", err)
	}
	if rb.Format != "lt-rollback-snapshot" || rb.Version != "v2" || len(rb.AppliedIDs) != 5 {
		t.Fatalf("rollback snapshot wrong: format=%s version=%s applied=%v", rb.Format, rb.Version, rb.AppliedIDs)
	}

	// Apply the scripted decisions.
	for _, c := range run1.Conflicts {
		var decision, note string
		var value any
		switch {
		case c.MemoryID == "mem_legacy_leg_002" && c.Field == "scope":
			decision, note = "current", "keep session scope"
		case c.MemoryID == "mem_legacy_leg_003" && c.Field == "content":
			decision, note = "candidate", "use snapshot text"
		case c.MemoryID == "mem_legacy_leg_003" && c.Field == "valid_until":
			decision, note, value = "custom", "extend", "2028-01-01T00:00:00Z"
		}
		updated, err := svc.ResolveConflict(run1.ID, c.ID, decision, value, note)
		if err != nil {
			t.Fatalf("resolve %s/%s: %v", c.MemoryID, c.Field, err)
		}
		_ = updated
	}

	leg2, err := svc.GetMemory("mem_legacy_leg_002")
	if err != nil {
		t.Fatal(err)
	}
	if leg2.Scope != (Scope{Type: "session", ID: "sess-old-2026-01"}) {
		t.Fatalf("leg_002 scope after current decision = %+v", leg2.Scope)
	}
	leg3, err := svc.GetMemory("mem_legacy_leg_003")
	if err != nil {
		t.Fatal(err)
	}
	if !contains(leg3.Content, "500 元") {
		t.Fatalf("leg_003 content after candidate decision = %q", leg3.Content)
	}
	if leg3.ValidUntil != "2028-01-01T00:00:00Z" {
		t.Fatalf("leg_003 valid_until after custom = %q", leg3.ValidUntil)
	}
	if leg3.Revision != 5 { // pilot rev 3, two resolutions on this memory
		t.Fatalf("leg_003 revision = %d want 5", leg3.Revision)
	}

	// Resolving an already-resolved conflict is rejected.
	first := run1.Conflicts[0]
	if _, err := svc.ResolveConflict(run1.ID, first.ID, "current", nil, "again"); err == nil {
		t.Fatal("double resolution must fail")
	}
	// Invalid custom timestamp is rejected.
	bad := run1.Conflicts[2]
	if _, err := svc.ResolveConflict(run1.ID, bad.ID, "custom", "not-a-time", ""); err == nil {
		t.Fatal("invalid custom time must fail")
	}

	// The archived conflict file was rewritten with decisions.
	if err := svc.Store().ReadJSON(run1.ConflictArchiveFile, &archive); err != nil {
		t.Fatal(err)
	}
	for _, c := range archive.Conflicts {
		if c.Status == "pending" || c.ResolvedAt == "" || c.Decision == "" {
			t.Fatalf("archived conflict not finalized: %+v", c)
		}
	}
}

func TestSecondRunAndRollbackRestoresState(t *testing.T) {
	svc, _ := newTestService(t)
	if err := SeedPilotScenario(svc); err != nil {
		t.Fatal(err)
	}
	run1, err := svc.RunMigration()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range run1.Conflicts {
		var value any
		decision := "current"
		if c.Field == "content" {
			decision = "candidate"
		}
		if c.Field == "valid_until" {
			decision, value = "custom", "2028-01-01T00:00:00Z"
		}
		if _, err := svc.ResolveConflict(run1.ID, c.ID, decision, value, "test"); err != nil {
			t.Fatal(err)
		}
	}
	pkg, _, err := svc.Export()
	if err != nil {
		t.Fatal(err)
	}
	if len(pkg.Memories) != 7 {
		t.Fatalf("export before delete = %d memories want 7", len(pkg.Memories))
	}
	if _, err := svc.DeleteMemory("mem_legacy_leg_004", "演示：用户清除该记忆", "demo-cli"); err != nil {
		t.Fatal(err)
	}

	run2, err := svc.RunMigration()
	if err != nil {
		t.Fatal(err)
	}
	if run2.Inserted != 0 || run2.Unchanged != 4 || run2.ConflictFieldCount != 2 {
		t.Fatalf("run2 summary wrong: inserted=%d unchanged=%d cf=%d", run2.Inserted, run2.Unchanged, run2.ConflictFieldCount)
	}
	if len(run2.SkippedDeleted) != 2 {
		t.Fatalf("run2 skipped = %d want 2", len(run2.SkippedDeleted))
	}
	pendingFields := map[string]bool{}
	for _, c := range run2.Conflicts {
		if c.Status != "pending" {
			t.Fatalf("run2 conflict should stay pending: %+v", c)
		}
		pendingFields[c.MemoryID+"."+c.Field] = true
	}
	if !pendingFields["mem_legacy_leg_002.scope"] || !pendingFields["mem_legacy_leg_003.valid_until"] {
		t.Fatalf("unexpected pending fields: %v", pendingFields)
	}

	rolled, err := svc.RollbackRun(run2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rolled.Status != "rolled_back" || rolled.Rollback == nil {
		t.Fatalf("rollback result wrong: %+v", rolled.Status)
	}
	if rolled.Rollback.RestoredMemories != 6 || rolled.Rollback.RestoredTombstones != 2 {
		t.Fatalf("rollback counts = %d/%d want 6/2", rolled.Rollback.RestoredMemories, rolled.Rollback.RestoredTombstones)
	}
	st := svc.Store().StateSnapshot()
	if len(st.Memories) != 6 || len(st.Tombstones) != 2 {
		t.Fatalf("state after rollback = %d memories / %d tombstones", len(st.Memories), len(st.Tombstones))
	}
	if _, err := svc.GetMemory("mem_legacy_leg_004"); err == nil {
		t.Fatal("leg_004 must stay deleted after rollback")
	}
	// Review is closed on a rolled-back run.
	if _, err := svc.ResolveConflict(run2.ID, run2.Conflicts[0].ID, "current", nil, ""); err == nil {
		t.Fatal("resolve on rolled-back run must fail")
	}
	// Rollback is not idempotent-successful.
	if _, err := svc.RollbackRun(run2.ID); err == nil {
		t.Fatal("double rollback must fail")
	}

	// The pre-deletion export must not restore leg_004.
	report, err := svc.ImportPackage(pkg)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.SkippedDeleted) != 1 || report.SkippedDeleted[0].MemoryID != "mem_legacy_leg_004" {
		t.Fatalf("import after rollback blocked = %+v", report.SkippedDeleted)
	}
}

func TestRollbackFreshRunRestoresEmptyState(t *testing.T) {
	svc, _ := newTestService(t)
	run, err := svc.RunMigration()
	if err != nil {
		t.Fatal(err)
	}
	if run.Inserted != 8 {
		t.Fatalf("fresh run inserted = %d want 8", run.Inserted)
	}
	rolled, err := svc.RollbackRun(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	st := svc.Store().StateSnapshot()
	if len(st.Memories) != 0 {
		t.Fatalf("rollback of insert-only run should restore empty state, got %d", len(st.Memories))
	}
	if rolled.Rollback.RestoredMemories != 0 {
		t.Fatalf("restored = %d", rolled.Rollback.RestoredMemories)
	}
}

func TestListRunsAndArchiveFiles(t *testing.T) {
	svc, _ := newTestService(t)
	if _, err := svc.RunMigration(); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunMigration(); err != nil {
		t.Fatal(err)
	}
	runs, err := svc.ListRuns()
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 {
		t.Fatalf("runs = %d want 2", len(runs))
	}
	files, err := svc.ArchiveFiles()
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	hasV2Conflict, hasV2Rollback := false, false
	for _, f := range files {
		kinds[f.Kind]++
		if f.Kind == "conflict" && f.Version == "v2" {
			hasV2Conflict = true
		}
		if f.Kind == "rollback" && f.Version == "v2" {
			hasV2Rollback = true
		}
	}
	if !hasV2Conflict || !hasV2Rollback {
		t.Fatalf("missing versioned archives: %+v", kinds)
	}
	if kinds["run"] < 2 || kinds["snapshot"] < 1 || kinds["state"] != 1 {
		t.Fatalf("archive kinds unexpected: %+v", kinds)
	}
}

func assertFileExists(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected file %s: %v", path, err)
	}
}

func contains(s, sub string) bool {
	if len(sub) == 0 {
		return true
	}
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
