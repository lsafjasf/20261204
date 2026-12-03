package conv

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// MockSource reads the local mock fixtures. All retention decisions and summary
// candidates originate here; the compressor never hard-codes them.
type MockSource struct {
	Dir string
}

// NewMockSource creates a MockSource rooted at dir.
func NewMockSource(dir string) *MockSource {
	return &MockSource{Dir: dir}
}

func (m *MockSource) readJSON(name string, dst any) error {
	path := filepath.Join(m.Dir, name)
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read mock %s: %w", name, err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("parse mock %s: %w", name, err)
	}
	return nil
}

// LoadMessages loads mock/messages.json.
func (m *MockSource) LoadMessages() (MessagesFixture, error) {
	var f MessagesFixture
	err := m.readJSON("messages.json", &f)
	return f, err
}

// LoadNewMessages loads mock/new_messages.json (post-compression arrivals).
func (m *MockSource) LoadNewMessages() (MessagesFixture, error) {
	var f MessagesFixture
	err := m.readJSON("new_messages.json", &f)
	return f, err
}

// LoadGoals loads mock/goals.json.
func (m *MockSource) LoadGoals() (GoalsFixture, error) {
	var f GoalsFixture
	err := m.readJSON("goals.json", &f)
	return f, err
}

// LoadRetention loads mock/retention.json.
func (m *MockSource) LoadRetention() (RetentionFixture, error) {
	var f RetentionFixture
	err := m.readJSON("retention.json", &f)
	return f, err
}

// LoadCandidates loads mock/candidates.json.
func (m *MockSource) LoadCandidates() (CandidatesFixture, error) {
	var f CandidatesFixture
	err := m.readJSON("candidates.json", &f)
	return f, err
}

// SelectCandidate deterministically picks the summary candidate: highest score
// first, ties broken by ascending ID.
func SelectCandidate(candidates []SummaryCandidate) (SummaryCandidate, error) {
	if len(candidates) == 0 {
		return SummaryCandidate{}, fmt.Errorf("no summary candidates in mock")
	}
	ordered := make([]SummaryCandidate, len(candidates))
	copy(ordered, candidates)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Score != ordered[j].Score {
			return ordered[i].Score > ordered[j].Score
		}
		return ordered[i].ID < ordered[j].ID
	})
	return ordered[0], nil
}

// ActiveGoals returns goals whose status is "active" (unfinished).
func ActiveGoals(goals []Goal) []Goal {
	out := make([]Goal, 0, len(goals))
	for _, g := range goals {
		if g.Status == "active" {
			out = append(out, g)
		}
	}
	return out
}

// RetainedConstraints returns constraints whose mock decision is retained.
func RetainedConstraints(constraints []HardConstraint) []HardConstraint {
	out := make([]HardConstraint, 0, len(constraints))
	for _, c := range constraints {
		if c.Retained {
			out = append(out, c)
		}
	}
	return out
}
