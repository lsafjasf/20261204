// Package mock provides locally-served, deterministic stand-ins for the
// sub-question decomposition and candidate-recall services. No network
// dependency is required; the same implementation backs the in-process
// client and the httptest.Server used by the HTTP boundary.
package mock

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	"github.com/lsafjasf/20261204/retrieval/internal/model"
)

// SplitSpec describes one sub-question as produced by the decomposition mock.
type SplitSpec struct {
	Text         string   `json:"text"`
	Dependencies []string `json:"dependencies"`
}

// SplitResponse is the decomposition output for a complex question.
type SplitResponse struct {
	Subs []SplitSpec `json:"subs"`
}

// RecallRequest is one paged recall call.
type RecallRequest struct {
	Query    string `json:"query"`
	Cursor   string `json:"cursor"`
	PageSize int    `json:"pageSize"`
}

// RecallResponse is one page of candidates.
type RecallResponse struct {
	Items      []model.EvidenceItem `json:"items"`
	NextCursor string               `json:"nextCursor,omitempty"`
	HasMore    bool                 `json:"hasMore"`
}

// Service is the local mock implementation.
type Service struct {
	// gapQueries forces an empty recall when a query contains a key.
	gapQueries map[string]bool
}

// New builds a mock service. gapKeywords mark queries that return no evidence.
func New(gapKeywords ...string) *Service {
	gaps := make(map[string]bool, len(gapKeywords))
	for _, keyword := range gapKeywords {
		gaps[strings.ToLower(strings.TrimSpace(keyword))] = true
	}
	return &Service{gapQueries: gaps}
}

// Split decomposes a complex question into a dependency DAG deterministically.
// The rules intentionally cover branching, shared dependencies and gaps:
//   - S1: scoping question, no dependencies (root)
//   - S2: evidence gathering, depends on S1
//   - S3: second evidence branch, depends on S1
//   - S4: synthesis, depends on S2 and S3
func (s *Service) Split(question string) SplitResponse {
	stem := strings.TrimSpace(question)
	subs := []SplitSpec{
		{Text: "界定问题边界: " + stem},
		{Text: "收集正面证据: " + stem, Dependencies: []string{"S1"}},
		{Text: "收集反面证据: " + stem, Dependencies: []string{"S1"}},
		{Text: "综合并合并证据: " + stem, Dependencies: []string{"S2", "S3"}},
	}
	return SplitResponse{Subs: subs}
}

// Recall returns one deterministic page for a query.
func (s *Service) Recall(req RecallRequest) RecallResponse {
	pageSize := req.PageSize
	if pageSize <= 0 {
		pageSize = 3
	}

	if s.isGap(req.Query) {
		return RecallResponse{Items: []model.EvidenceItem{}, HasMore: false}
	}

	base := hash(req.Query)
	total := 7 // fixed candidate pool per query; enough to span 3 pages
	start := decodeCursor(req.Cursor)
	if start > total {
		start = total
	}
	end := min(start+pageSize, total)

	items := make([]model.EvidenceItem, 0, end-start)
	for index := start; index < end; index++ {
		items = append(items, model.EvidenceItem{
			ID:     fmt.Sprintf("E-%s-%d", base[:6], index+1),
			Source: fmt.Sprintf("mock://kb/%s#%d", base[:8], index+1),
			Title:  fmt.Sprintf("候选 %d for %q", index+1, truncate(req.Query, 24)),
			Score:  100 - index*7,
		})
	}

	hasMore := end < total
	resp := RecallResponse{Items: items, HasMore: hasMore}
	if hasMore {
		resp.NextCursor = encodeCursor(end)
	}
	return resp
}

func (s *Service) isGap(query string) bool {
	lower := strings.ToLower(query)
	for keyword := range s.gapQueries {
		if keyword != "" && strings.Contains(lower, keyword) {
			return true
		}
	}
	return false
}

// Fingerprint returns the de-duplication key for a sub-question.
func Fingerprint(text string, deps []string) string {
	ordered := append([]string(nil), deps...)
	slices.Sort(ordered)
	return hash(strings.TrimSpace(text) + "|" + strings.Join(ordered, ","))[:12]
}

func hash(input string) string {
	sum := sha1.Sum([]byte(input))
	return hex.EncodeToString(sum[:])
}

func truncate(input string, limit int) string {
	runes := []rune(input)
	if len(runes) <= limit {
		return input
	}
	return string(runes[:limit]) + "…"
}

func encodeCursor(offset int) string {
	return fmt.Sprintf("c%d", offset)
}

func decodeCursor(cursor string) int {
	var offset int
	if _, err := fmt.Sscanf(cursor, "c%d", &offset); err != nil {
		return 0
	}
	return offset
}
