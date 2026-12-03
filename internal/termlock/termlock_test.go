package termlock

import (
	"path/filepath"
	"testing"
	"time"

	"xling/internal/langdetect"
)

func TestLoadMissingFileGivesEmptyStore(t *testing.T) {
	store, err := Load(filepath.Join(t.TempDir(), "nested", "locks.json"))
	if err != nil {
		t.Fatalf("Load missing file: %v", err)
	}
	if views := store.List("glv1-x"); len(views) != 0 {
		t.Fatalf("expected no locks, got %+v", views)
	}
}

func TestUpsertListDeleteRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locks.json")
	store, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	lock, err := store.Upsert("container", langdetect.English, langdetect.Chinese, "容器", "glv1-aaa", now)
	if err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if lock.GlossaryVersion != "glv1-aaa" {
		t.Fatalf("unexpected version on lock: %+v", lock)
	}

	reloaded, err := Load(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	got, ok := reloaded.Lookup("container", langdetect.English, langdetect.Chinese)
	if !ok || got.LockedText != "容器" {
		t.Fatalf("persisted lock mismatch: %+v ok=%v", got, ok)
	}

	views := reloaded.List("glv1-bbb")
	if len(views) != 1 || !views[0].Stale {
		t.Fatalf("expected one stale lock against glv1-bbb, got %+v", views)
	}

	if err := reloaded.Delete("container", langdetect.English, langdetect.Chinese); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := reloaded.Delete("container", langdetect.English, langdetect.Chinese); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestUpsertUpdatesVersion(t *testing.T) {
	store, _ := Load(filepath.Join(t.TempDir(), "locks.json"))
	now := time.Now()
	if _, err := store.Upsert("latency", langdetect.English, langdetect.Chinese, "延迟", "glv1-old", now); err != nil {
		t.Fatal(err)
	}
	updated, err := store.Upsert("latency", langdetect.English, langdetect.Chinese, "时延", "glv1-new", now)
	if err != nil {
		t.Fatal(err)
	}
	if updated.LockedText != "时延" || updated.GlossaryVersion != "glv1-new" {
		t.Fatalf("update did not apply: %+v", updated)
	}
	if len(store.List("glv1-new")) != 1 {
		t.Fatalf("expected exactly one lock after update, got %+v", store.List("glv1-new"))
	}
}
