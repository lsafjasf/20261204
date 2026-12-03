package domain

import "time"

// VersionCoordinate identifies one model or tool and its recorded version.
// All version data in this service originates from the local mock package;
// the service never calls a network version service.
type VersionCoordinate struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"` // model | tool
	Version string `json:"version"`
	Channel string `json:"channel,omitempty"`
	Note    string `json:"note,omitempty"`
}

// CoordinateKey returns the stable identity of a coordinate.
func (c VersionCoordinate) CoordinateKey() string {
	return c.Kind + ":" + c.Name
}

// DiffChangeType classifies a coordinate comparison.
type DiffChangeType string

const (
	DiffUnchanged DiffChangeType = "unchanged"
	DiffChanged   DiffChangeType = "changed"
	DiffAdded     DiffChangeType = "added"
	DiffRemoved   DiffChangeType = "removed"
)

// VersionDiff is one model/tool version difference with a Chinese prompt.
type VersionDiff struct {
	Kind              string         `json:"kind"`
	Name              string         `json:"name"`
	Change            DiffChangeType `json:"change"`
	From              string         `json:"from,omitempty"`
	To                string         `json:"to,omitempty"`
	Severity          string         `json:"severity"` // high | medium | low | info | none
	Message           string         `json:"message"`
	RequiresReconfirm bool           `json:"requiresReconfirm"`
}

// DiffReport is the complete model/tool version comparison between the
// handover baseline and the receiver's current local-mock environment.
type DiffReport struct {
	Source       EnvironmentRef `json:"source"`
	Target       EnvironmentRef `json:"target"`
	Diffs        []VersionDiff  `json:"diffs"`
	Changed      bool           `json:"changed"`
	ChangedCount int            `json:"changedCount"`
	Fingerprint  string         `json:"fingerprint"`
	CheckedAt    time.Time      `json:"checkedAt"`
	MockSource   string         `json:"mockSource"`
	Notice       string         `json:"notice"`
}
