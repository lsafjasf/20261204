// Package evidence supplies cross-block evidence candidates.
// Production deployments would call an external service; here the provider
// is simulated entirely by a deterministic local mock.
package evidence

import (
	"fmt"
	"strings"

	"docchunker/internal/docchunker"
)

// CrossBlockEvidence records why two adjacent blocks might need a joint
// boundary review, keeping the previous/next sentences and source coords.
type CrossBlockEvidence struct {
	ID           string          `json:"id"`
	LeftID       string          `json:"leftBlockId"`
	RightID      string          `json:"rightBlockId"`
	Reason       string          `json:"reason"`
	PrevSentence string          `json:"prevSentence"`
	PrevSpan     docchunker.Span `json:"prevSpan"`
	NextSentence string          `json:"nextSentence"`
	NextSpan     docchunker.Span `json:"nextSpan"`
	Confidence   float64         `json:"confidence"`
}

// Provider abstracts an evidence backend.
type Provider interface {
	Collect(blocks []docchunker.Block) []CrossBlockEvidence
}

// MockProvider is a deterministic local simulation (no network calls).
type MockProvider struct{}

func NewMockProvider() MockProvider { return MockProvider{} }

func (MockProvider) Collect(blocks []docchunker.Block) []CrossBlockEvidence {
	out := []CrossBlockEvidence{}
	n := 0
	for i := 0; i+1 < len(blocks); i++ {
		left, right := blocks[i], blocks[i+1]
		reason, ok := candidateReason(left, right)
		if !ok {
			continue
		}
		n++
		prevSentence, prevSpan := nearestSentence(blocks, i, -1)
		nextSentence, nextSpan := nearestSentence(blocks, i+1, 1)
		out = append(out, CrossBlockEvidence{
			ID:           fmt.Sprintf("E%04d", n),
			LeftID:       left.ID,
			RightID:      right.ID,
			Reason:       reason,
			PrevSentence: prevSentence,
			PrevSpan:     prevSpan,
			NextSentence: nextSentence,
			NextSpan:     nextSpan,
			Confidence:   mockConfidence(n),
		})
	}
	return out
}

func candidateReason(a, b docchunker.Block) (string, bool) {
	if a.Kind != b.Kind {
		return "kind-transition:" + a.Kind + "->" + b.Kind, true
	}
	if a.Kind == docchunker.KindSentence && openClause(strings.TrimSpace(a.Text)) {
		return "unfinished-clause", true
	}
	return "", false
}

func openClause(s string) bool {
	if s == "" {
		return false
	}
	runes := []rune(s)
	last := runes[len(runes)-1]
	return last == ',' || last == ';' || last == ':' || last == '，' || last == '；' || last == '：'
}

func nearestSentence(blocks []docchunker.Block, idx, dir int) (string, docchunker.Span) {
	for j := idx; j >= 0 && j < len(blocks); j += dir {
		if blocks[j].Kind == docchunker.KindSentence {
			return strings.TrimSpace(blocks[j].Text), blocks[j].Span
		}
	}
	// Fall back to the nearest block of any kind so neighboring context is
	// always retained even at kind-transition boundaries.
	for j := idx; j >= 0 && j < len(blocks); j += dir {
		return strings.TrimSpace(blocks[j].Text), blocks[j].Span
	}
	return "", docchunker.Span{}
}

func mockConfidence(n int) float64 {
	return 0.5 + float64(n%5)*0.1
}
