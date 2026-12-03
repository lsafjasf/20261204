package cache

import (
	"errors"
	"testing"

	"privacygate/internal/mask"
	"privacygate/internal/model"
)

func sampleEntry(key, policyID, version string) model.CacheEntry {
	return model.CacheEntry{
		Key: key, PolicyID: policyID, PolicyVersion: version,
		Model: "m", Purpose: "p", Content: "ok",
		ResponseReport: mask.Report{OK: true},
	}
}

func TestGetMissesWhenPolicyVersionChanges(t *testing.T) {
	c, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("new cache: %v", err)
	}
	entry := sampleEntry("k1", "general-chat", "general-chat#3")
	if err := c.Set(entry); err != nil {
		t.Fatalf("set: %v", err)
	}

	if _, err := c.Get("k1", "general-chat#3"); err != nil {
		t.Fatalf("same version should hit: %v", err)
	}
	if _, err := c.Get("k1", "general-chat#4"); !errors.Is(err, ErrMiss) {
		t.Fatalf("new version must miss, got %v", err)
	}
	// Stale entry file is removed on the version-mismatch miss.
	if _, err := c.Get("k1", "general-chat#4"); !errors.Is(err, ErrMiss) {
		t.Fatalf("expected continued miss, got %v", err)
	}
}

func TestInvalidateVersionRemovesOnlyStaleEntries(t *testing.T) {
	c, _ := New(t.TempDir())
	_ = c.Set(sampleEntry("fresh", "general-chat", "general-chat#3"))
	_ = c.Set(sampleEntry("stale", "medical-chat", "medical-chat#1"))

	current := map[string]string{
		"general-chat": "general-chat#3",
		"medical-chat": "medical-chat#2",
	}
	removed, err := c.InvalidateVersion(current)
	if err != nil {
		t.Fatalf("invalidate: %v", err)
	}
	if removed != 1 {
		t.Fatalf("expected 1 stale removal, got %d", removed)
	}
	if _, err := c.Get("fresh", "general-chat#3"); err != nil {
		t.Fatalf("fresh entry should survive: %v", err)
	}
}

func TestClearRemovesAllEntries(t *testing.T) {
	c, _ := New(t.TempDir())
	_ = c.Set(sampleEntry("a", "p", "p#1"))
	_ = c.Set(sampleEntry("b", "p", "p#2"))
	removed, err := c.Clear()
	if err != nil || removed != 2 {
		t.Fatalf("expected 2 removed, got %d err=%v", removed, err)
	}
}

func TestKeyIsStableAndOrderIndependentForMaps(t *testing.T) {
	payload := map[string]any{"b": 2, "a": map[string]any{"x": 1}}
	k1, err := Key("m", "p", payload)
	if err != nil {
		t.Fatalf("key: %v", err)
	}
	k2, _ := Key("m", "p", map[string]any{"a": map[string]any{"x": 1}, "b": 2})
	if k1 != k2 {
		t.Fatalf("cache key must be stable for equal payloads: %s != %s", k1, k2)
	}
}
