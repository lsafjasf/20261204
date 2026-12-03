// Package glossary holds the multilingual term glossary. The glossary is a
// first-class, versioned input to retrieval: it is kept separate from both
// question language and document language, and every locked translation
// records the glossary version it was locked against.
package glossary

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"

	"xling/internal/langdetect"
)

// Candidate is one proposed translation of a term.
type Candidate struct {
	Text       string  `json:"text"`
	Confidence float64 `json:"confidence"`
}

// Entry is a single source term with all translation candidates per
// target language.
type Entry struct {
	ID      string                          `json:"id"`
	Term    string                          `json:"term"`
	Source  langdetect.Code                 `json:"source"`
	Targets map[langdetect.Code][]Candidate `json:"targets"`
}

// Conflict describes a term that has competing candidate translations in the
// same target language. It is surfaced separately in the UI.
type Conflict struct {
	Term       string          `json:"term"`
	Source     langdetect.Code `json:"source"`
	Target     langdetect.Code `json:"target"`
	Candidates []Candidate     `json:"candidates"`
}

// Versioned bundles a glossary snapshot with its content hash.
type Versioned struct {
	Version string  `json:"version"`
	Entries []Entry `json:"entries"`
}

// Build constructs a Versioned glossary and computes a deterministic version
// hash over the entries (ids, terms, languages and candidates all included).
func Build(entries []Entry) Versioned {
	sorted := make([]Entry, len(entries))
	copy(sorted, entries)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })

	h := sha256.New()
	for _, entry := range sorted {
		h.Write([]byte(entry.ID))
		h.Write([]byte{0})
		h.Write([]byte(entry.Term))
		h.Write([]byte{0})
		h.Write([]byte(entry.Source))
		h.Write([]byte{0})

		targets := make([]langdetect.Code, 0, len(entry.Targets))
		for target := range entry.Targets {
			targets = append(targets, target)
		}
		sort.Slice(targets, func(i, j int) bool { return targets[i] < targets[j] })
		for _, target := range targets {
			h.Write([]byte(target))
			h.Write([]byte{0})
			candidates := append([]Candidate(nil), entry.Targets[target]...)
			sort.Slice(candidates, func(i, j int) bool {
				if candidates[i].Text != candidates[j].Text {
					return candidates[i].Text < candidates[j].Text
				}
				return candidates[i].Confidence < candidates[j].Confidence
			})
			for _, candidate := range candidates {
				h.Write([]byte(candidate.Text))
				h.Write([]byte{0})
				h.Write([]byte(hex.EncodeToString([]byte{
					byte(candidate.Confidence * 100),
				})))
			}
			h.Write([]byte{0})
		}
		h.Write([]byte{'\n'})
	}

	sum := hex.EncodeToString(h.Sum(nil))
	return Versioned{Version: "glv1-" + sum[:12], Entries: sorted}
}

// Find returns the entry whose source term matches, or nil.
func (v Versioned) Find(term string, source langdetect.Code) *Entry {
	for i := range v.Entries {
		entry := &v.Entries[i]
		if entry.Source == source && entry.Term == term {
			return entry
		}
	}
	return nil
}

// Conflicts returns every term with multiple candidates for one target
// language. The glossary is the authoritative place to detect these so the
// retrieval layer and API share one definition.
func (v Versioned) Conflicts() []Conflict {
	var conflicts []Conflict
	for _, entry := range v.Entries {
		targets := make([]langdetect.Code, 0, len(entry.Targets))
		for target := range entry.Targets {
			targets = append(targets, target)
		}
		sort.Slice(targets, func(i, j int) bool { return targets[i] < targets[j] })
		for _, target := range targets {
			candidates := entry.Targets[target]
			if len(candidates) > 1 {
				sorted := append([]Candidate(nil), candidates...)
				sort.Slice(sorted, func(i, j int) bool {
					return sorted[i].Confidence > sorted[j].Confidence
				})
				conflicts = append(conflicts, Conflict{
					Term:       entry.Term,
					Source:     entry.Source,
					Target:     target,
					Candidates: sorted,
				})
			}
		}
	}
	return conflicts
}
