package docgroup

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
)

// EvidenceRecord is one entry in the local mock evidence store.
type EvidenceRecord struct {
	EvidenceID string  `json:"evidenceId"`
	DocID      string  `json:"docId"`
	LineageID  string  `json:"lineageId,omitempty"`
	Lang       string  `json:"lang,omitempty"`
	Snippet    string  `json:"snippet"`
	Score      float64 `json:"score"`
}

// MockEvidenceProvider selects key evidence from a local mock file. No network
// access and no third-party dependencies are involved.
type MockEvidenceProvider struct {
	byDoc     map[string]EvidenceRecord
	byLineage map[string]EvidenceRecord
	fallback  *EvidenceRecord
	source    string
}

// NewMockEvidenceProvider loads evidence records from a local JSON file.
func NewMockEvidenceProvider(path string) (*MockEvidenceProvider, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read mock evidence %q: %w", path, err)
	}
	var file struct {
		Records  []EvidenceRecord `json:"records"`
		Fallback *EvidenceRecord  `json:"fallback,omitempty"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("parse mock evidence %q: %w", path, err)
	}

	provider := &MockEvidenceProvider{
		byDoc:     map[string]EvidenceRecord{},
		byLineage: map[string]EvidenceRecord{},
		fallback:  file.Fallback,
		source:    path,
	}
	for _, record := range file.Records {
		if record.DocID != "" {
			provider.byDoc[record.DocID] = record
		}
		if record.LineageID != "" {
			provider.byLineage[record.LineageID] = record
		}
	}
	return provider, nil
}

// EvidenceFor chooses evidence deterministically: a member-level mock record
// wins over a lineage-level record, then the group fallback; among member
// records the highest mock score, then the smallest member key, breaks ties.
func (p *MockEvidenceProvider) EvidenceFor(_ context.Context, group *DocumentGroup) (*Evidence, error) {
	candidates := make([]EvidenceRecord, 0, len(group.Members))
	seen := map[string]bool{}
	for _, member := range group.Members {
		record, ok := p.byDoc[member.DocID]
		if !ok || seen[record.EvidenceID] {
			continue
		}
		seen[record.EvidenceID] = true
		candidates = append(candidates, record)
	}

	if len(candidates) == 0 && group.LineageID != "" {
		if record, ok := p.byLineage[group.LineageID]; ok {
			candidates = append(candidates, record)
		}
	}
	if len(candidates) == 0 && p.fallback != nil {
		candidates = append(candidates, *p.fallback)
	}
	if len(candidates) == 0 {
		return nil, nil
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Score != candidates[j].Score {
			return candidates[i].Score > candidates[j].Score
		}
		return candidates[i].DocID < candidates[j].DocID
	})
	best := candidates[0]
	return &Evidence{
		EvidenceID: best.EvidenceID,
		DocID:      best.DocID,
		Snippet:    best.Snippet,
		Score:      best.Score,
		Provider:   "mock:" + p.source,
	}, nil
}
