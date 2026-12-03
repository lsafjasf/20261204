package atomicfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteAtomicAndOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "report.json")
	if err := Write(path, []byte("first"), 0o644); err != nil {
		t.Fatalf("Write first: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "first" {
		t.Fatalf("read after write: %q err=%v", got, err)
	}
	if err := Write(path, []byte("second"), 0o644); err != nil {
		t.Fatalf("Write overwrite: %v", err)
	}
	got, _ = os.ReadFile(path)
	if string(got) != "second" {
		t.Fatalf("overwrite content = %q", got)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 || entries[0].Name() != "report.json" {
		t.Fatalf("directory entries = %v, want only report.json", entries)
	}
}
