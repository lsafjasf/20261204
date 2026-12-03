package memory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// goldenDir is the task-provided reference artifact tree left by the
// scenario run. Tests skip when the tree is absent (e.g. a clean checkout
// of the committed source branch).
const goldenDir = "../../artifacts/memory"

func goldenAvailable(t *testing.T) bool {
	t.Helper()
	if _, err := os.Stat(filepath.Join(goldenDir, "state.json")); err != nil {
		t.Skipf("golden artifacts not present: %v", err)
		return false
	}
	return true
}

func TestGoldenArtifactTreeIsReadable(t *testing.T) {
	if !goldenAvailable(t) {
		return
	}
	svc, err := NewService(goldenDir, "golden-test")
	if err != nil {
		t.Fatalf("open golden store: %v", err)
	}
	runs, err := svc.ListRuns()
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]*MigrationRun{}
	for i := range runs {
		byID[runs[i].ID] = &runs[i]
	}
	first, ok := byID["mig_e388ee15cc94"]
	if !ok {
		t.Fatalf("golden run mig_e388ee15cc94 missing; have %d runs", len(runs))
	}
	if first.Status != "completed" || first.Inserted != 5 || first.ConflictFieldCount != 3 {
		t.Fatalf("golden run1 summary wrong: %+v", first)
	}
	for _, c := range first.Conflicts {
		if c.Status == "pending" {
			t.Fatalf("golden run1 conflict %s should be resolved", c.ID)
		}
	}
	second, ok := byID["mig_945ecf94e4eb"]
	if !ok {
		t.Fatal("golden run mig_945ecf94e4eb missing")
	}
	if second.Status != "rolled_back" || second.Rollback == nil {
		t.Fatalf("golden run2 should be rolled back: %+v", second.Status)
	}
	if second.Rollback.RestoredMemories != 6 || second.Rollback.RestoredTombstones != 2 {
		t.Fatalf("golden rollback counts = %+v", second.Rollback)
	}
	files, err := svc.ArchiveFiles()
	if err != nil {
		t.Fatal(err)
	}
	wantPaths := map[string]bool{
		"archive/conflicts/v2/mig_e388ee15cc94.json": true,
		"archive/rollback/v2/mig_e388ee15cc94.json":  true,
		"archive/conflicts/v2/mig_945ecf94e4eb.json": true,
		"archive/rollback/v2/mig_945ecf94e4eb.json":  true,
		"exports/exp_dcd0b30bc46e.json":              true,
	}
	seen := map[string]bool{}
	for _, f := range files {
		seen[f.Path] = true
	}
	for p := range wantPaths {
		if !seen[p] {
			t.Fatalf("golden archive listing missing %s", p)
		}
	}
}

func TestGoldenExportPackageImportRespectsTombstone(t *testing.T) {
	if !goldenAvailable(t) {
		return
	}
	raw, err := os.ReadFile(filepath.Join(goldenDir, "exports", "exp_dcd0b30bc46e.json"))
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := ParseExportPackage(raw)
	if err != nil {
		t.Fatalf("parse golden export: %v", err)
	}
	if len(pkg.Memories) != 7 {
		t.Fatalf("golden export memories = %d want 7", len(pkg.Memories))
	}

	// Import into an isolated store where leg_004 was already cleared.
	svc, _ := newTestService(t)
	_, err = svc.Store().withState(func(st *State) error {
		st.Tombstones = append(st.Tombstones, Tombstone{
			MemoryID:  "mem_legacy_leg_004",
			DeletedAt: "2026-12-03T19:17:26.612325539Z",
			Reason:    "演示：用户清除该记忆",
			Source:    "demo-cli",
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	report, err := svc.ImportPackage(pkg)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.SkippedDeleted) != 1 || report.SkippedDeleted[0].MemoryID != "mem_legacy_leg_004" {
		t.Fatalf("golden package import must block leg_004: %+v", report.SkippedDeleted)
	}
	if _, err := svc.GetMemory("mem_legacy_leg_004"); err == nil {
		t.Fatal("leg_004 must not be restored from golden package")
	}
	if report.Added != 6 {
		t.Fatalf("golden package should add 6 memories, added=%d report=%+v", report.Added, report)
	}
}

func TestGoModDeclaresGo124AndNoRequires(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	text := string(raw)
	if !strings.Contains(text, "module memorymigrate") {
		t.Fatal("go.mod module path changed")
	}
	if !strings.Contains(text, "go 1.24") {
		t.Fatal("go.mod must declare go 1.24 (standard-library-only constraint)")
	}
	if strings.Contains(text, "require") {
		t.Fatal("go.mod must not require third-party modules")
	}
}
