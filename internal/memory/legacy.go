package memory

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// LegacyMock is the local mock source for old session memory samples. It is
// backed by a frozen JSON snapshot file (no network calls).
type LegacyMock struct {
	dataDir string
}

// NewLegacyMock creates a mock source rooted at dataDir and ensures the
// bundled seed snapshot is present.
func NewLegacyMock(dataDir string) (*LegacyMock, error) {
	if _, err := EnsureLegacySnapshot(dataDir); err != nil {
		return nil, fmt.Errorf("memory: seed legacy snapshot: %w", err)
	}
	return &LegacyMock{dataDir: dataDir}, nil
}

// SnapshotPath returns the absolute snapshot file path.
func (m *LegacyMock) SnapshotPath() string {
	return filepath.Join(m.dataDir, legacyDir, legacySnapshotName)
}

// Load reads and parses the frozen legacy snapshot.
func (m *LegacyMock) Load() (*LegacySnapshot, error) {
	raw, err := os.ReadFile(m.SnapshotPath())
	if err != nil {
		return nil, fmt.Errorf("memory: read legacy snapshot: %w", err)
	}
	var snap LegacySnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, fmt.Errorf("memory: parse legacy snapshot: %w", err)
	}
	if snap.SnapshotID == "" {
		snap.SnapshotID = legacySnapshotID
	}
	return &snap, nil
}

// SessionView is the API projection of a legacy session with its record count.
type SessionView struct {
	SessionID   string `json:"session_id"`
	UserID      string `json:"user_id"`
	Title       string `json:"title"`
	StartedAt   string `json:"started_at"`
	MemoryCount int    `json:"memory_count"`
}

// SessionViews lists legacy sessions with memory counts.
func (m *LegacyMock) SessionViews(snap *LegacySnapshot) []SessionView {
	counts := map[string]int{}
	for _, mem := range snap.Memories {
		counts[mem.SessionID]++
	}
	views := make([]SessionView, 0, len(snap.Sessions))
	for _, sess := range snap.Sessions {
		views = append(views, SessionView{
			SessionID:   sess.SessionID,
			UserID:      sess.UserID,
			Title:       sess.Title,
			StartedAt:   sess.StartedAt,
			MemoryCount: counts[sess.SessionID],
		})
	}
	return views
}

// RecordsForSession returns the raw v1 records belonging to a session.
func (m *LegacyMock) RecordsForSession(snap *LegacySnapshot, sessionID string) []LegacyMemory {
	out := []LegacyMemory{}
	for _, mem := range snap.Memories {
		if mem.SessionID == sessionID {
			out = append(out, mem)
		}
	}
	return out
}

// MapToMemory converts one v1 sample into the v2 structure, preserving the
// scope boundary, validity window and source citation.
//
// Time handling mirrors the archived reference behavior:
//   - created_at/valid_from are normalized to UTC RFC3339;
//   - valid_until keeps the original expiresAt text (offset preserved);
//   - conflict comparison still compares instants.
func MapToMemory(snap *LegacySnapshot, lm LegacyMemory, mappedAt string) Memory {
	scope := mapScope(lm)
	label := "旧会话 " + lm.SessionID
	return Memory{
		ID:         legacyMemoryID(lm.MemoryID),
		Content:    lm.Text,
		Scope:      scope,
		ValidFrom:  normalizeUTC(lm.CreatedAt),
		ValidUntil: lm.ExpiresAt,
		Sources: []SourceRef{{
			Kind:     lm.Source.Kind,
			Ref:      lm.Source.Ref,
			URL:      lm.Source.URL,
			Label:    label,
			Snapshot: snap.SnapshotID,
		}},
		Tags:          []string{"legacy", "v1"},
		SchemaVersion: 2,
		Status:        "active",
		Origin:        "legacy-migration",
		CreatedAt:     normalizeUTC(lm.CreatedAt),
		UpdatedAt:     mappedAt,
		Revision:      1,
	}
}

func mapScope(lm LegacyMemory) Scope {
	switch lm.Audience {
	case "session":
		return Scope{Type: "session", ID: lm.SessionID}
	case "user":
		return Scope{Type: "user", ID: lm.UserID}
	case "global":
		return Scope{Type: "global", ID: "*"}
	default:
		return Scope{Type: lm.Audience, ID: lm.SessionID}
	}
}

// candidateTimeValue returns the normalized UTC value used for conflict
// comparison/display of a validity field.
func candidateTimeValue(raw string) any {
	if raw == "" {
		return nil
	}
	return normalizeUTC(raw)
}
