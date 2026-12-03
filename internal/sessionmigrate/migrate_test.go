package sessionmigrate

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	store, err := NewStore(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	return NewService(store)
}

func recordBySession(t *testing.T, report *Report, id string) *Record {
	t.Helper()
	for _, r := range report.State.Records {
		if r.SessionID == id {
			return r
		}
	}
	t.Fatalf("record for %s not found", id)
	return nil
}

func rbStatusByID(report *Report, id string) string {
	for _, p := range report.State.RollbackPoints {
		if p.RollbackPointID == id {
			return p.Status
		}
	}
	return ""
}

func TestRunDemoScenarioInvariants(t *testing.T) {
	svc := newTestService(t)
	report, err := svc.RunDemo()
	if err != nil {
		t.Fatalf("RunDemo: %v", err)
	}

	wantTotals := Totals{
		Sessions: 3, Records: 3, Succeeded: 1, RolledBack: 2,
		RollbackPoints: 3, Snapshots: 3, Findings: 30,
		BlockedVerdicts: 1, GraphsPreserved: 2, GraphsBroken: 0,
	}
	if report.Totals != wantTotals {
		t.Fatalf("totals = %+v, want %+v", report.Totals, wantTotals)
	}
	if report.Toolchain == "" || report.Module != ModulePath {
		t.Fatalf("report meta wrong: toolchain=%q module=%q", report.Toolchain, report.Module)
	}
	if report.MockModel.Name != JudgeName || len(report.LegacyClients) != 2 {
		t.Fatalf("mock/legacy clients wrong: %+v %+v", report.MockModel, report.LegacyClients)
	}

	branch := recordBySession(t, report, "sess-demo-branch")
	if branch.Status != StatusSucceeded || branch.CurrentSchemaAfter != SchemaV2 {
		t.Fatalf("branch record wrong: status=%s after=%s", branch.Status, branch.CurrentSchemaAfter)
	}
	if branch.Graph == nil || !branch.Graph.Preserved || branch.Graph.FingerprintBefore != refBranchFingerprint {
		t.Fatalf("branch graph wrong: %+v", branch.Graph)
	}
	if branch.Legacy == nil || !branch.Legacy.StrictV1DecodeOK || branch.Legacy.DroppedForLegacy != 8 {
		t.Fatalf("branch legacy info wrong: %+v", branch.Legacy)
	}
	if rbStatusByID(report, branch.RollbackPointID) != RollbackRetained {
		t.Fatalf("branch rb status = %q", rbStatusByID(report, branch.RollbackPointID))
	}
	// The strict v1 projection must decode with DisallowUnknownFields.
	legacyBytes, err := svc.Store.ReadBytes(branch.Legacy.File)
	if err != nil {
		t.Fatalf("read legacy projection: %v", err)
	}
	if _, err := decodeStrictV1(legacyBytes); err != nil {
		t.Fatalf("strict v1 projection not readable by old client: %v", err)
	}
	// The v2 session itself must NOT decode as strict v1: old clients cannot
	// read the unknown v2 structure (session wrapper / position / scope).
	v2Bytes, err := svc.Store.ReadBytes("sessions/sess-demo-branch.json")
	if err != nil {
		t.Fatalf("read v2 session: %v", err)
	}
	if _, err := decodeStrictV1(v2Bytes); err == nil {
		t.Fatal("expected strict v1 decode of v2 document to fail")
	}
	// Snapshot is byte-identical to the embedded v1 seed.
	seedRaw := seedRaw(t, "sess-demo-branch")
	snapBytes, err := svc.Store.ReadBytes(branch.SnapshotFile)
	if err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	if string(snapBytes) != string(seedRaw) || sha256Hex(snapBytes) != branch.SnapshotSHA256 {
		t.Fatal("branch snapshot does not match original seed bytes/checksum")
	}
	var current map[string]any
	if err := json.Unmarshal(v2Bytes, &current); err != nil {
		t.Fatal(err)
	}
	if current["schema_version"] != SchemaV2 {
		t.Fatalf("branch current schema = %v", current["schema_version"])
	}

	manual := recordBySession(t, report, "sess-demo-manual")
	if manual.Status != StatusRolledBack || manual.FailStage != "manual_rollback" {
		t.Fatalf("manual record wrong: %+v", manual)
	}
	if manual.Rollback == nil || !manual.Rollback.Manual || manual.Rollback.RollbackPointStatus != RollbackRestored {
		t.Fatalf("manual rollback info wrong: %+v", manual.Rollback)
	}
	if manual.Graph == nil || manual.Graph.FingerprintBefore != refManualFingerprint || !manual.Graph.Preserved {
		t.Fatalf("manual graph wrong: %+v", manual.Graph)
	}
	if rbStatusByID(report, manual.RollbackPointID) != RollbackRestored {
		t.Fatalf("manual rb status wrong")
	}
	manualCurrent, err := svc.Store.ReadBytes("sessions/sess-demo-manual.json")
	if err != nil {
		t.Fatal(err)
	}
	if sha256Hex(manualCurrent) != manual.SnapshotSHA256 {
		t.Fatal("manual session was not restored to the snapshot bytes")
	}
	if len(manual.Stages) != 8 {
		t.Fatalf("manual stages = %d, want 7 pipeline + 1 rollback", len(manual.Stages))
	}
	if manual.Stages[len(manual.Stages)-1].Name != "rollback" || manual.Stages[len(manual.Stages)-1].Status != StageOK {
		t.Fatalf("last stage should be rollback ok: %+v", manual.Stages[len(manual.Stages)-1])
	}

	blocked := recordBySession(t, report, "sess-demo-rollback")
	if blocked.Status != StatusRolledBack || blocked.FailStage != "compatibility" {
		t.Fatalf("blocked record wrong: %+v", blocked)
	}
	if blocked.Compat == nil || !blocked.Compat.Blocked || blocked.Compat.LegacyCompatible {
		t.Fatalf("blocked compat summary wrong: %+v", blocked.Compat)
	}
	if blocked.Graph != nil {
		t.Fatalf("blocked record must not attach a graph report, got %+v", blocked.Graph)
	}
	if blocked.Legacy != nil {
		t.Fatalf("blocked migration must not write a legacy projection")
	}
	if blocked.Rollback == nil || blocked.Rollback.Manual || blocked.Rollback.RollbackPointStatus != RollbackRolledBack {
		t.Fatalf("auto rollback info wrong: %+v", blocked.Rollback)
	}
	if rbStatusByID(report, blocked.RollbackPointID) != RollbackRolledBack {
		t.Fatalf("blocked rb status wrong")
	}
	blockedCurrent, err := svc.Store.ReadBytes("sessions/sess-demo-rollback.json")
	if err != nil {
		t.Fatal(err)
	}
	if sha256Hex(blockedCurrent) != blocked.SnapshotSHA256 {
		t.Fatal("blocked session was not restored after auto rollback")
	}
	if _, err := svc.Store.ReadBytes("legacy/sess-demo-rollback.v1.json"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy file for blocked session should not exist, err=%v", err)
	}

	// Persisted records reload independently from disk.
	reloaded, err := svc.Store.LoadRecords()
	if err != nil || len(reloaded) != 3 {
		t.Fatalf("reload records: %d err=%v", len(reloaded), err)
	}
}

func TestRollbackThenRemigrateCycle(t *testing.T) {
	svc := newTestService(t)
	if _, err := svc.RunDemo(); err != nil {
		t.Fatal(err)
	}
	report, err := svc.BuildReport()
	if err != nil {
		t.Fatal(err)
	}
	branch := recordBySession(t, report, "sess-demo-branch")

	rolled, err := svc.Rollback(branch.MigrationID, "test recovery-page rollback")
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if rolled.Status != StatusRolledBack || rolled.FailStage != "manual_rollback" {
		t.Fatalf("rolled record wrong: %+v", rolled)
	}
	current, err := svc.Store.ReadBytes("sessions/sess-demo-branch.json")
	if err != nil {
		t.Fatal(err)
	}
	if sha256Hex(current) != branch.SnapshotSHA256 {
		t.Fatal("branch not restored to v1 snapshot")
	}

	// Re-migrating the restored v1 session succeeds and preserves the graph.
	again, err := svc.MigrateSession("sess-demo-branch", "retest")
	if err != nil {
		t.Fatalf("re-migrate: %v", err)
	}
	if again.Status != StatusSucceeded || again.Graph.FingerprintBefore != refBranchFingerprint {
		t.Fatalf("re-migration wrong: status=%s fp=%s", again.Status, again.Graph.FingerprintBefore)
	}
	v2, err := svc.Store.ReadBytes("sessions/sess-demo-branch.json")
	if err != nil {
		t.Fatal(err)
	}
	if got := sha256Hex(v2); got == branch.SnapshotSHA256 {
		t.Fatal("re-migrated session should differ from v1 snapshot")
	}

	// Migrating an already-v2 session is a no-op report, not a new record.
	noop, err := svc.MigrateSession("sess-demo-branch", "repeat")
	if err != nil {
		t.Fatal(err)
	}
	if noop.Status != StatusAlreadyMigrated || noop.MigrationID != "" {
		t.Fatalf("already-migrated guard wrong: %+v", noop)
	}
	records, err := svc.Store.LoadRecords()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 4 {
		t.Fatalf("expected 4 persisted records (3 demo + re-migrate), got %d", len(records))
	}
}

func TestRollbackUnknownMigration(t *testing.T) {
	svc := newTestService(t)
	if _, err := svc.Rollback("mig-does-not-exist", "x"); err == nil {
		t.Fatal("expected error for unknown migration")
	}
}
