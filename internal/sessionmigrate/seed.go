package sessionmigrate

import (
	"embed"
	"fmt"
)

//go:embed seeddata/*.json
var seedFS embed.FS

// DemoSeedIDs is the canonical demo scenario order.
var DemoSeedIDs = []string{"sess-demo-branch", "sess-demo-manual", "sess-demo-rollback"}

// SeedSession is one canonical legacy fixture ready to be written to data.
type SeedSession struct {
	ID      string
	RelPath string
	Raw     []byte
}

// DemoSeeds loads the embedded session-state/1.0 fixtures.
func DemoSeeds() ([]SeedSession, error) {
	seeds := make([]SeedSession, 0, len(DemoSeedIDs))
	for _, id := range DemoSeedIDs {
		raw, err := seedFS.ReadFile("seeddata/" + id + ".json")
		if err != nil {
			return nil, fmt.Errorf("load seed %s: %w", id, err)
		}
		seeds = append(seeds, SeedSession{
			ID:      id,
			RelPath: "sessions/" + id + ".json",
			Raw:     raw,
		})
	}
	return seeds, nil
}
