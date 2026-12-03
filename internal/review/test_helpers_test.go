package review

import (
	"path/filepath"
	"testing"
	"time"
)

func newTestEngine(t *testing.T) (*Engine, *Store) {
	t.Helper()
	store := NewStore(filepath.Join(t.TempDir(), "data"))
	if err := EnsureSeed(store); err != nil {
		t.Fatalf("seed: %v", err)
	}
	engine := NewEngine(store, DefaultThresholds())
	base := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	engine.Now = func() time.Time {
		base = base.Add(time.Second)
		return base
	}
	return engine, store
}
