package memory

import (
	_ "embed"
	"os"
	"path/filepath"
)

// seedSnapshotJSON is the bundled local-mock sample of old session memories.
// It is the same fixture shipped under artifacts/memory/legacy-snapshots.
//
//go:embed testdata/legacy_snapshot.json
var seedSnapshotJSON []byte

// EnsureLegacySnapshot makes sure the data directory contains a frozen copy
// of the bundled legacy snapshot. The snapshot is never mutated afterwards:
// migration only reads it and records its id/path.
func EnsureLegacySnapshot(dataDir string) (string, error) {
	dir := filepath.Join(dataDir, legacyDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	full := filepath.Join(dir, legacySnapshotName)
	if _, err := os.Stat(full); os.IsNotExist(err) {
		if err := os.WriteFile(full, seedSnapshotJSON, 0o644); err != nil {
			return "", err
		}
	}
	return full, nil
}

// SeedSnapshotBytes returns the embedded legacy snapshot bytes.
func SeedSnapshotBytes() []byte { return seedSnapshotJSON }
