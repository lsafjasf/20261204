package store

import (
	"errors"
	"path/filepath"
	"testing"
)

type doc struct {
	Version int64  `json:"version"`
	Name    string `json:"name"`
}

func TestWriteCreatesMonotonicVersions(t *testing.T) {
	s := openTestStore(t)

	rev1, err := s.WriteJSON("tasks/t1/thing", &doc{Name: "a"})
	if err != nil || rev1 != 1 {
		t.Fatalf("first write rev=%d err=%v", rev1, err)
	}
	rev2, err := s.WriteJSON("tasks/t1/thing", &doc{Name: "b"})
	if err != nil || rev2 != 2 {
		t.Fatalf("second write rev=%d err=%v", rev2, err)
	}
	rev3, err := s.WriteJSON("tasks/t1/thing", &doc{Name: "c"})
	if err != nil || rev3 != 3 {
		t.Fatalf("third write rev=%d err=%v", rev3, err)
	}

	versions, err := s.Versions("tasks/t1/thing")
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 2 || versions[0] != 1 || versions[1] != 2 {
		t.Fatalf("historical versions = %v, want [1 2]", versions)
	}

	var old doc
	if err := s.ReadVersionJSON("tasks/t1/thing", 1, &old); err != nil {
		t.Fatal(err)
	}
	if old.Name != "a" {
		t.Fatalf("v1 name=%q, want a", old.Name)
	}

	var cur doc
	if err := s.ReadJSON("tasks/t1/thing", &cur); err != nil {
		t.Fatal(err)
	}
	if cur.Name != "c" {
		t.Fatalf("current name=%q, want c", cur.Name)
	}
}

func TestReadMissingReturnsNotFound(t *testing.T) {
	s := openTestStore(t)
	var d doc
	if err := s.ReadJSON("tasks/missing/x", &d); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err=%v, want ErrNotFound", err)
	}
	if err := s.ReadVersionJSON("tasks/missing/x", 9, &d); !errors.Is(err, ErrNotFound) {
		t.Fatalf("version err=%v, want ErrNotFound", err)
	}
}

func TestAppendAndReadHistory(t *testing.T) {
	s := openTestStore(t)
	type entry struct {
		Seq int `json:"seq"`
	}
	for i := 1; i <= 3; i++ {
		if err := s.AppendJSON("tasks/t1/log", &entry{Seq: i}); err != nil {
			t.Fatal(err)
		}
	}
	var got []entry
	if err := s.ReadHistoryJSON("tasks/t1/log", &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Seq != 1 || got[2].Seq != 3 {
		t.Fatalf("history=%v", got)
	}
}

func TestRootScopingRejectsEscape(t *testing.T) {
	s := openTestStore(t)
	// os.Root refuses paths that resolve outside the store directory.
	if _, err := s.root.Stat(filepath.Join("..", "outside.txt")); err == nil {
		t.Fatal("expected os.Root to block parent-directory escape")
	}
}

func TestLockIsReentrant(t *testing.T) {
	s := openTestStore(t)
	rel1, err := s.Lock("k")
	if err != nil {
		t.Fatal(err)
	}
	rel2, err := s.Lock("k")
	if err != nil {
		t.Fatal(err)
	}
	rel2()
	rel1()
	if _, ok := s.locked["k"]; ok {
		t.Fatal("lock entry should be removed after matching releases")
	}
}

func openTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}
