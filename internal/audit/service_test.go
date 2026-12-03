package audit_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lsafjasf/20261204/licenseaudit/internal/audit"
	"github.com/lsafjasf/20261204/licenseaudit/internal/mock"
	"github.com/lsafjasf/20261204/licenseaudit/internal/model"
	"github.com/lsafjasf/20261204/licenseaudit/internal/seed"
	"github.com/lsafjasf/20261204/licenseaudit/internal/store"
)

type harness struct {
	t      *testing.T
	root   string
	st     *store.Store
	svc    *audit.Service
	server *mock.Server
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	root := t.TempDir()
	if _, err := seed.Write(root); err != nil {
		t.Fatalf("seed: %v", err)
	}
	st := store.New(root)
	srv, err := mock.StartFile(st.MockFixturePath())
	if err != nil {
		t.Fatalf("mock: %v", err)
	}
	t.Cleanup(srv.Close)
	client := mock.NewClient(srv.URL())
	svc := audit.New(st, client, client)
	fixed := time.Date(2026, 12, 4, 2, 30, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return fixed })
	return &harness{t: t, root: root, st: st, svc: svc, server: srv}
}

func (h *harness) runAudit() *model.AuditReport {
	h.t.Helper()
	report, err := h.svc.Run(context.Background(), audit.RunOptions{
		At: seed.ReferenceAt(), Actor: "test:audit", MockURL: h.server.URL(),
	})
	if err != nil {
		h.t.Fatalf("run audit: %v", err)
	}
	return report
}

func conflictMap(t *testing.T, ledger *model.ConflictLedger) map[string]model.ConflictRecord {
	t.Helper()
	out := make(map[string]model.ConflictRecord, len(ledger.Conflicts))
	for _, c := range ledger.Conflicts {
		out[c.ID] = c
	}
	return out
}

func TestAuditScenarioDetectsAllBranches(t *testing.T) {
	h := newHarness(t)
	report := h.runAudit()

	if report.Summary.Total != 8 || report.Summary.Compliant != 2 || report.Summary.Conflict != 6 {
		t.Fatalf("summary = %+v", report.Summary)
	}
	wantKinds := map[string]int{
		string(model.ViolationUse):          2,
		string(model.ViolationRegion):       2,
		string(model.ViolationExpired):      2,
		string(model.ViolationNotEffective): 1,
	}
	for kind, want := range wantKinds {
		if report.Summary.ByKind[kind] != want {
			t.Errorf("kind %s count = %d, want %d (all=%v)", kind, report.Summary.ByKind[kind], want, report.Summary.ByKind)
		}
	}
	if report.Summary.ReplacementReady != 4 {
		t.Fatalf("replacement ready = %d, want 4", report.Summary.ReplacementReady)
	}

	ledger, err := h.svc.ListConflicts()
	if err != nil {
		t.Fatal(err)
	}
	cm := conflictMap(t, ledger)
	if len(cm) != 6 {
		t.Fatalf("ledger has %d conflicts", len(cm))
	}

	cf4 := cm["CF-0004"]
	if len(cf4.Candidates) != 1 || cf4.Candidates[0].Eligible {
		t.Fatalf("CF-0004 should have one ineligible expired candidate: %+v", cf4.Candidates)
	}
	if !strings.Contains(cf4.NoReplacementReason, "alt-legacy-mirror-expired") {
		t.Fatalf("CF-0004 reason should name failed candidate: %q", cf4.NoReplacementReason)
	}
	if cf4.Status != model.ConflictOpen || cf4.ProcessingStatus != model.ProcMockSuggested {
		t.Fatalf("CF-0004 initial state wrong: %s/%s", cf4.Status, cf4.ProcessingStatus)
	}

	cf6 := cm["CF-0006"]
	if len(cf6.Candidates) != 0 || !strings.Contains(cf6.NoReplacementReason, "禁") {
		t.Fatalf("CF-0006 should have empty mock suggestions + embargo reason: %+v reason=%q", cf6.Candidates, cf6.NoReplacementReason)
	}

	for _, rec := range ledger.Conflicts {
		if len(rec.History) != 2 {
			t.Fatalf("%s history len = %d, want 2 (detected + mock.suggested)", rec.ID, len(rec.History))
		}
		if rec.LicensePage == nil || len(rec.LicensePage.SHA256) != 64 {
			t.Fatalf("%s license page not fetched via interface", rec.ID)
		}
	}

	// Re-running is idempotent: no duplicate conflict records.
	h.runAudit()
	ledger2, _ := h.svc.ListConflicts()
	if len(ledger2.Conflicts) != 6 {
		t.Fatalf("re-run duplicated conflicts: %d", len(ledger2.Conflicts))
	}
}

func TestResolveAllAppliesReplacementsAndBlockedReasons(t *testing.T) {
	h := newHarness(t)
	h.runAudit()

	result, err := h.svc.ResolveAll("test:auto")
	if err != nil {
		t.Fatalf("resolve all: %v", err)
	}
	if len(result.Replaced) != 4 || len(result.Blocked) != 2 {
		t.Fatalf("result = %+v", result)
	}

	ledger, _ := h.svc.ListConflicts()
	cm := conflictMap(t, ledger)
	wantReplacement := map[string]string{
		"CF-0001": "alt-open-industry-report",
		"CF-0002": "alt-global-open-dataset",
		"CF-0003": "alt-paper-ccby",
		"CF-0005": "alt-current-stdlib-docs",
	}
	for id, candidate := range wantReplacement {
		rec := cm[id]
		if rec.Status != model.ConflictResolved || rec.ProcessingStatus != model.ProcReplaced {
			t.Errorf("%s state = %s/%s", id, rec.Status, rec.ProcessingStatus)
		}
		if rec.Decision == nil || rec.Decision.EffectiveSourceID != candidate {
			t.Errorf("%s decision = %+v", id, rec.Decision)
		}
		last := rec.History[len(rec.History)-1]
		if last.Snapshot.Status != model.ConflictResolved || last.Snapshot.ProcessingStatus != model.ProcReplaced {
			t.Errorf("%s final snapshot not preserved: %+v", id, last.Snapshot)
		}
		if len(rec.History) != 3 {
			t.Errorf("%s history = %d entries", id, len(rec.History))
		}
	}
	for _, id := range []string{"CF-0004", "CF-0006"} {
		rec := cm[id]
		if rec.Status != model.ConflictBlocked || rec.ProcessingStatus != model.ProcUnusable {
			t.Errorf("%s state = %s/%s", id, rec.Status, rec.ProcessingStatus)
		}
		if rec.Decision == nil || rec.Decision.Reason == "" {
			t.Errorf("%s blocked decision must carry explicit reason", id)
		}
	}

	reg, err := h.st.LoadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	cit3, _ := reg.Citation("CIT-03")
	if cit3.ReplacementSourceID != "alt-open-industry-report" || cit3.ResolvedAt == nil {
		t.Fatalf("registry citation resolution not updated: %+v", cit3)
	}
	cit6, _ := reg.Citation("CIT-06")
	if cit6.ReplacementSourceID != "" || cit6.ResolvedAt == nil {
		t.Fatalf("blocked citation should record resolution note but no replacement: %+v", cit6)
	}
}

func TestManualResolveValidation(t *testing.T) {
	h := newHarness(t)
	h.runAudit()

	// An ineligible candidate cannot be applied.
	_, err := h.svc.Resolve("CF-0003", audit.ActionReplace, "alt-paper-nc-sa", "", "test")
	if !errors.Is(err, store.ErrValidation) {
		t.Fatalf("expected ErrValidation for ineligible candidate, got %v", err)
	}
	// The eligible CC BY candidate is accepted.
	rec, err := h.svc.Resolve("CF-0003", audit.ActionReplace, "alt-paper-ccby", "", "test")
	if err != nil {
		t.Fatalf("manual replace: %v", err)
	}
	if rec.Status != model.ConflictResolved {
		t.Fatalf("status = %s", rec.Status)
	}
	// Unknown record maps to NotFound.
	_, err = h.svc.Resolve("CF-9999", audit.ActionClose, "", "", "test")
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	// mark_unusable requires an explicit reason.
	_, err = h.svc.Resolve("CF-0006", audit.ActionMarkUnusable, "", "  ", "test")
	if !errors.Is(err, store.ErrValidation) {
		t.Fatalf("expected ErrValidation for empty reason, got %v", err)
	}
	rec, err = h.svc.Resolve("CF-0006", audit.ActionMarkUnusable, "", "地区禁运且无合规替代", "test")
	if err != nil {
		t.Fatalf("manual mark unusable: %v", err)
	}
	if rec.Status != model.ConflictBlocked {
		t.Fatalf("status = %s", rec.Status)
	}
}

func TestExportWritesArtifactAndLedgerSnapshots(t *testing.T) {
	h := newHarness(t)
	h.runAudit()
	if _, err := h.svc.ResolveAll("test:auto"); err != nil {
		t.Fatal(err)
	}
	report := h.runAudit() // fresh report reflecting resolved ledger

	rec, err := h.svc.Export(report, "json", "test:export")
	if err != nil {
		t.Fatalf("export json: %v", err)
	}
	if rec.Status != model.ExportCompleted || rec.ProcessingStatus != model.ExportProcWritten {
		t.Fatalf("export state = %s/%s", rec.Status, rec.ProcessingStatus)
	}
	if len(rec.History) != 3 {
		t.Fatalf("export history = %d", len(rec.History))
	}
	artifact := h.st.ExportPath(rec.FileName)
	data, err := os.ReadFile(artifact)
	if err != nil {
		t.Fatalf("artifact missing: %v", err)
	}
	sum := sha256.Sum256(data)
	if rec.SHA256 != hex.EncodeToString(sum[:]) || rec.Bytes != int64(len(data)) {
		t.Fatal("export checksum/size mismatch")
	}

	csvRec, err := h.svc.Export(report, "csv", "test:export")
	if err != nil {
		t.Fatalf("export csv: %v", err)
	}
	csvData, err := os.ReadFile(h.st.ExportPath(csvRec.FileName))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(csvData)), "\n")
	if len(lines) != 9 {
		t.Fatalf("csv should have header + 8 rows, got %d lines", len(lines))
	}
	if !strings.HasPrefix(lines[0], "run_id,audit_at,citation_id") {
		t.Fatalf("unexpected csv header: %s", lines[0])
	}

	if _, err := h.svc.Export(report, "xml", "test"); !errors.Is(err, store.ErrValidation) {
		t.Fatalf("expected validation error for xml format, got %v", err)
	}

	ledger, err := h.svc.ListExports()
	if err != nil {
		t.Fatal(err)
	}
	if len(ledger.Exports) != 2 {
		t.Fatalf("export ledger should hold 2 records, got %d", len(ledger.Exports))
	}
	raw, err := os.ReadFile(filepath.Join(h.root, "audit", "exports.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"processing_status": "written"`) {
		t.Fatal("exports.json must retain processing status")
	}
	if !strings.Contains(string(raw), `"snapshot"`) {
		t.Fatal("exports.json must retain history snapshots")
	}
}
