package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"embedding-migration/internal/index"
)

func TestOpenMissingAndUpdateRoundTrip(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.Path() != filepath.Join(dir, MappingFileName) {
		t.Fatalf("path = %s", st.Path())
	}
	now := time.Now().UTC()
	cp, err := st.Update(func(m *MappingFile) {
		m.ActiveVersion = "v2"
		m.Versions = append(m.Versions, index.Meta{VersionID: "v2", ModelID: "m2", Dim: 768})
		m.Documents["doc-1"] = DocumentMapping{
			ID: "doc-1", Title: "t", TopicID: "tp", GroupID: "g",
			Versions: map[string]DocVersionRef{
				"v1": {VersionID: "v1", ModelID: "m1", Dim: 256, IndexedAt: now},
				"v2": {VersionID: "v2", ModelID: "m2", Dim: 768, IndexedAt: now},
			},
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if cp.ActiveVersion != "v2" || len(cp.Documents["doc-1"].Versions) != 2 {
		t.Fatalf("update copy wrong: %+v", cp)
	}
	if _, err := os.Stat(st.Path()); err != nil {
		t.Fatalf("mapping file not written: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".tmp" {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}

	// Reopen from disk and verify persistence.
	st2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := st2.Get()
	if m.ActiveVersion != "v2" || m.SchemaVersion != SchemaVersion {
		t.Fatalf("reloaded mapping wrong: active=%s schema=%d", m.ActiveVersion, m.SchemaVersion)
	}
	if got := m.Documents["doc-1"].Versions["v2"]; got.Dim != 768 || got.ModelID != "m2" {
		t.Fatalf("reloaded version ref wrong: %+v", got)
	}
}

func TestOpenCorruptFileErrors(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, MappingFileName)
	if err := os.WriteFile(p, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Fatal("expected error opening corrupt mapping")
	}
}
