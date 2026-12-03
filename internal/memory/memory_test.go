package memory

import (
	"bytes"
	"encoding/json"
	"testing"
)

func newTestService(t *testing.T) (*Service, string) {
	t.Helper()
	dir := t.TempDir()
	svc, err := NewService(dir, "test-exporter")
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return svc, dir
}

func mustLoadSnapshot(t *testing.T, svc *Service) *LegacySnapshot {
	t.Helper()
	snap, err := svc.Legacy().Load()
	if err != nil {
		t.Fatalf("load snapshot: %v", err)
	}
	return snap
}

func findLegacy(snap *LegacySnapshot, id string) *LegacyMemory {
	for i := range snap.Memories {
		if snap.Memories[i].MemoryID == id {
			return &snap.Memories[i]
		}
	}
	return nil
}

func TestLegacyIDMapping(t *testing.T) {
	cases := map[string]string{
		"LEG-001": "mem_legacy_leg_001",
		"LEG-008": "mem_legacy_leg_008",
	}
	for in, want := range cases {
		if got := legacyMemoryID(in); got != want {
			t.Fatalf("legacyMemoryID(%s)=%s want %s", in, got, want)
		}
	}
}

func TestMapToMemoryPreservesScopeValidityAndSources(t *testing.T) {
	svc, _ := newTestService(t)
	snap := mustLoadSnapshot(t, svc)

	leg3 := findLegacy(snap, "LEG-003")
	if leg3 == nil {
		t.Fatal("LEG-003 missing from bundled snapshot")
	}
	m := MapToMemory(snap, *leg3, "2026-12-04T00:00:00Z")
	if m.ID != "mem_legacy_leg_003" {
		t.Fatalf("id = %q", m.ID)
	}
	if m.Scope != (Scope{Type: "user", ID: "u-1002"}) {
		t.Fatalf("scope = %+v", m.Scope)
	}
	if m.ValidFrom != "2026-02-14T06:31:00Z" {
		t.Fatalf("valid_from normalized = %q", m.ValidFrom)
	}
	// The original offset text is preserved verbatim in valid_until.
	if m.ValidUntil != "2026-12-31T23:59:59+08:00" {
		t.Fatalf("valid_until raw = %q", m.ValidUntil)
	}
	if !sameInstant(m.ValidUntil, "2026-12-31T15:59:59Z") {
		t.Fatal("valid_until instant comparison failed")
	}
	if len(m.Sources) != 1 {
		t.Fatalf("sources = %d", len(m.Sources))
	}
	src := m.Sources[0]
	if src.Kind != "chat_message" || src.Ref != "msg-2207" {
		t.Fatalf("source ref = %+v", src)
	}
	if src.URL != "https://mock.local/sessions/sess-old-2026-02/msg-2207" {
		t.Fatalf("source url = %q", src.URL)
	}
	if src.Label != "旧会话 sess-old-2026-02" || src.Snapshot != snap.SnapshotID {
		t.Fatalf("source label/snapshot = %q/%q", src.Label, src.Snapshot)
	}
	if m.SchemaVersion != 2 || m.Origin != "legacy-migration" || m.Status != "active" {
		t.Fatalf("v2 markers wrong: schema=%d origin=%s status=%s", m.SchemaVersion, m.Origin, m.Status)
	}
	if len(m.Tags) != 2 || m.Tags[0] != "legacy" || m.Tags[1] != "v1" {
		t.Fatalf("tags = %v", m.Tags)
	}

	leg1 := findLegacy(snap, "LEG-001")
	m1 := MapToMemory(snap, *leg1, "t")
	if m1.Scope != (Scope{Type: "session", ID: "sess-old-2026-01"}) {
		t.Fatalf("LEG-001 scope = %+v", m1.Scope)
	}
	if m1.ValidUntil != "2027-01-08T10:02:00+08:00" || !sameInstant(m1.ValidUntil, "2027-01-08T02:02:00Z") {
		t.Fatalf("LEG-001 validity preserved wrong: %q", m1.ValidUntil)
	}

	leg5 := findLegacy(snap, "LEG-005")
	m5 := MapToMemory(snap, *leg5, "t")
	if m5.Scope != (Scope{Type: "global", ID: "*"}) {
		t.Fatalf("LEG-005 scope = %+v", m5.Scope)
	}
	if m5.ValidUntil != "" {
		t.Fatalf("LEG-005 should have no expiry, got %q", m5.ValidUntil)
	}
}

func TestExportChecksumRoundTripAndTamper(t *testing.T) {
	svc, _ := newTestService(t)
	if _, err := svc.RunMigration(); err != nil {
		t.Fatal(err)
	}
	pkg, file, err := svc.Export()
	if err != nil {
		t.Fatal(err)
	}
	if pkg.Format != "lt-memory-export" || pkg.PackageVersion != 1 || pkg.SchemaVersion != 2 {
		t.Fatalf("package header wrong: %+v", pkg)
	}
	if len(pkg.Memories) != 8 {
		t.Fatalf("export memories = %d want 8", len(pkg.Memories))
	}
	if !verifyChecksum(pkg) {
		t.Fatal("fresh export checksum should verify")
	}
	if file == "" || !bytes.Contains([]byte(file), []byte("exports/exp_")) {
		t.Fatalf("archive file path = %q", file)
	}
	raw, err := json.Marshal(pkg)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseExportPackage(raw)
	if err != nil {
		t.Fatalf("ParseExportPackage: %v", err)
	}
	if !verifyChecksum(parsed) {
		t.Fatal("parsed package checksum should verify")
	}
	parsed.Memories[0].Content = "被篡改的内容"
	if verifyChecksum(parsed) {
		t.Fatal("tampered package must fail checksum verification")
	}
	if _, err := ParseExportPackage([]byte(`{"format":"nope"}`)); err == nil {
		t.Fatal("bad format must be rejected")
	}
}

func TestImportRoundTripPreservesFields(t *testing.T) {
	src, _ := newTestService(t)
	if _, err := src.RunMigration(); err != nil {
		t.Fatal(err)
	}
	pkg, _, err := src.Export()
	if err != nil {
		t.Fatal(err)
	}
	dst, dir2 := newTestService(t)
	report, err := dst.ImportPackage(pkg)
	if err != nil {
		t.Fatal(err)
	}
	if report.Added != 8 || len(report.Invalid) != 0 {
		t.Fatalf("import report = %+v", report)
	}
	got, err := dst.GetMemory("mem_legacy_leg_003")
	if err != nil {
		t.Fatal(err)
	}
	if got.Scope.Type != "user" || got.Scope.ID != "u-1002" {
		t.Fatalf("imported scope = %+v", got.Scope)
	}
	if got.ValidUntil != "2026-12-31T23:59:59+08:00" {
		t.Fatalf("imported valid_until = %q", got.ValidUntil)
	}
	if len(got.Sources) != 1 || got.Sources[0].Ref != "msg-2207" || got.Sources[0].Snapshot == "" {
		t.Fatalf("imported sources = %+v", got.Sources)
	}
	if dir2 == "" {
		t.Fatal("test dir missing")
	}
}

// TestTombstoneBlocksImportAndMigration is the core privacy requirement:
// after a memory is cleared, an older export package that still contains it
// must not restore the content.
func TestTombstoneBlocksImportAndMigration(t *testing.T) {
	svc, _ := newTestService(t)
	if _, err := svc.RunMigration(); err != nil {
		t.Fatal(err)
	}
	oldPkg, _, err := svc.Export()
	if err != nil {
		t.Fatal(err)
	}
	tomb, err := svc.DeleteMemory("mem_legacy_leg_001", "用户主动清除", "test")
	if err != nil {
		t.Fatal(err)
	}
	if tomb.MemoryID != "mem_legacy_leg_001" {
		t.Fatalf("tombstone = %+v", tomb)
	}
	if _, err := svc.GetMemory("mem_legacy_leg_001"); err == nil {
		t.Fatal("deleted memory should be gone")
	}

	report, err := svc.ImportPackage(oldPkg)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.SkippedDeleted) != 1 || report.SkippedDeleted[0].MemoryID != "mem_legacy_leg_001" {
		t.Fatalf("expected leg_001 blocked, got %+v", report.SkippedDeleted)
	}
	if _, err := svc.GetMemory("mem_legacy_leg_001"); err == nil {
		t.Fatal("import must not restore tombstoned memory")
	}
	ts := svc.Tombstones()
	found := false
	for _, x := range ts {
		if x.MemoryID == "mem_legacy_leg_001" {
			found = true
		}
	}
	if !found {
		t.Fatal("tombstone must persist after import")
	}

	// A later migration run must skip the cleared record too.
	run, err := svc.RunMigration()
	if err != nil {
		t.Fatal(err)
	}
	blocked := false
	for _, sk := range run.SkippedDeleted {
		if sk.MemoryID == "mem_legacy_leg_001" {
			blocked = true
		}
	}
	if !blocked {
		t.Fatalf("migration did not skip tombstoned leg_001: %+v", run.SkippedDeleted)
	}
	if _, err := svc.GetMemory("mem_legacy_leg_001"); err == nil {
		t.Fatal("migration must not restore tombstoned memory")
	}
}

func TestDeleteUnknownMemoryIsNotFound(t *testing.T) {
	svc, _ := newTestService(t)
	if _, err := svc.DeleteMemory("mem_missing", "x", "t"); !isNotFoundErr(err) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func isNotFoundErr(err error) bool {
	return err != nil && bytes.Contains([]byte(err.Error()), []byte("not found"))
}
