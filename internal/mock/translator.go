package mock

import (
	"sort"
	"strings"
	"unicode"

	"xling/internal/glossary"
	"xling/internal/langdetect"
	"xling/internal/termlock"
)

// LowConfidenceThreshold below this confidence a segment is surfaced in the
// separate low-confidence panel of the UI.
const LowConfidenceThreshold = 0.5

// SegmentKind classifies how one query token was handled.
type SegmentKind string

const (
	KindLocked   SegmentKind = "locked"
	KindGlossary SegmentKind = "glossary"
	KindLowConf  SegmentKind = "lowconf"
)

// Segment is one token of the original query plus its handling per target
// language. The original token is always retained so citations can stay tied
// to the source-language question.
type Segment struct {
	Token        string                     `json:"token"`
	Source       langdetect.Code            `json:"source"`
	Kind         SegmentKind                `json:"kind"`
	Confidence   float64                    `json:"confidence"`
	Conflicted   bool                       `json:"conflicted"`
	Candidates   []glossary.Candidate       `json:"candidates,omitempty"`
	Translations map[langdetect.Code]string `json:"translations"`
}

// LowConfidenceItem is the mock translator's low-confidence translation,
// shown separately from glossary conflicts in the UI.
type LowConfidenceItem struct {
	Token      string                     `json:"token"`
	Source     langdetect.Code            `json:"source"`
	Confidence float64                    `json:"confidence"`
	MockText   map[langdetect.Code]string `json:"mockText"`
	Reason     string                     `json:"reason"`
}

// Rewrite is the full translation-rewrite result. Rewrites are used for
// recall only and never replace original document content.
type Rewrite struct {
	ByTarget      map[langdetect.Code]string `json:"byTarget"`
	Segments      []Segment                  `json:"segments"`
	LowConfidence []LowConfidenceItem        `json:"lowConfidence"`
}

// Translator is the deterministic local mock translator. It consults the
// glossary and the user's locked terms; anything unknown gets an explicit
// low-confidence mock rendering instead of a fabricated answer.
type Translator struct {
	glossary glossary.Versioned
	locks    *termlock.Store
}

// NewTranslator wires the mock translator to its glossary snapshot and lock
// store.
func NewTranslator(g glossary.Versioned, locks *termlock.Store) *Translator {
	return &Translator{glossary: g, locks: locks}
}

// Rewrite tokenizes the query and produces one rewritten string per target
// language plus per-segment diagnostics.
func (t *Translator) Rewrite(query string, source langdetect.Code, targets []langdetect.Code) Rewrite {
	tokens := tokenize(query, source, t.dictionaryTerms(source))

	rewrite := Rewrite{
		ByTarget: map[langdetect.Code]string{},
	}
	joined := map[langdetect.Code][]string{}

	seenLow := map[string]bool{}
	for _, token := range tokens {
		segment := t.translateToken(token, source, targets)
		rewrite.Segments = append(rewrite.Segments, segment)
		for target, text := range segment.Translations {
			joined[target] = append(joined[target], text)
		}
		if segment.Kind == KindLowConf && !seenLow[token] {
			seenLow[token] = true
			rewrite.LowConfidence = append(rewrite.LowConfidence, LowConfidenceItem{
				Token:      token,
				Source:     source,
				Confidence: segment.Confidence,
				MockText:   segment.Translations,
				Reason:     "no glossary entry; local mock fallback used for recall only",
			})
		}
	}

	for target, parts := range joined {
		rewrite.ByTarget[target] = strings.Join(parts, " ")
	}
	return rewrite
}

func (t *Translator) translateToken(token string, source langdetect.Code, targets []langdetect.Code) Segment {
	segment := Segment{
		Token:        token,
		Source:       source,
		Translations: map[langdetect.Code]string{},
	}

	lockedAny := false
	lockedTranslations := map[langdetect.Code]string{}
	for _, target := range targets {
		if locked, ok := t.locks.Lookup(token, source, target); ok {
			lockedAny = true
			lockedTranslations[target] = locked.LockedText
		}
	}
	if lockedAny {
		segment.Kind = KindLocked
		segment.Confidence = 1
		for _, target := range targets {
			if text, ok := lockedTranslations[target]; ok {
				segment.Translations[target] = text
			} else {
				segment.Translations[target] = mockFallback(token, target)
			}
		}
		return segment
	}

	if entry := t.glossary.Find(token, source); entry != nil {
		segment.Kind = KindGlossary
		bestConf := 0.0
		for _, target := range targets {
			candidates := entry.Targets[target]
			if len(candidates) == 0 {
				segment.Translations[target] = mockFallback(token, target)
				continue
			}
			best := bestCandidate(candidates)
			segment.Translations[target] = best.Text
			if best.Confidence > bestConf {
				bestConf = best.Confidence
			}
			if len(candidates) > 1 {
				segment.Conflicted = true
				segment.Candidates = append(segment.Candidates, candidates...)
			}
		}
		segment.Confidence = bestConf
		return segment
	}

	segment.Kind = KindLowConf
	segment.Confidence = 0.3
	for _, target := range targets {
		segment.Translations[target] = mockFallback(token, target)
	}
	return segment
}

func mockFallback(token string, target langdetect.Code) string {
	return "mock:" + string(target) + ":" + token
}

func bestCandidate(candidates []glossary.Candidate) glossary.Candidate {
	best := candidates[0]
	for _, candidate := range candidates[1:] {
		if candidate.Confidence > best.Confidence {
			best = candidate
		}
	}
	return best
}

// dictionaryTerms collects glossary terms and locked terms for greedy
// longest-match tokenization of CJK queries.
func (t *Translator) dictionaryTerms(source langdetect.Code) []string {
	terms := map[string]bool{}
	for _, entry := range t.glossary.Entries {
		if entry.Source == source {
			terms[entry.Term] = true
		}
	}
	for _, view := range t.locks.List(t.glossary.Version) {
		if view.Source == source {
			terms[view.Term] = true
		}
	}
	out := make([]string, 0, len(terms))
	for term := range terms {
		out = append(out, term)
	}
	sort.Slice(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}

func tokenize(text string, source langdetect.Code, dictionary []string) []string {
	if isCJK(source) {
		return tokenizeCJK(text, dictionary)
	}
	return tokenizeWords(text)
}

func isCJK(code langdetect.Code) bool {
	return code == langdetect.Chinese || code == langdetect.Japanese
}

// tokenizeWords splits Latin-style text on non-letter boundaries and
// lowercases the result.
func tokenizeWords(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r)
	})
}

// tokenizeCJK performs greedy longest-match against the glossary/lock
// dictionary, then falls back to individual runes (Han) or contiguous kana
// runs, which keeps unknown terms visible as low-confidence segments.
func tokenizeCJK(text string, dictionary []string) []string {
	runes := []rune(text)
	var tokens []string
	for i := 0; i < len(runes); {
		r := runes[i]
		if !unicode.Is(unicode.Han, r) && !unicode.Is(unicode.Hiragana, r) && !unicode.Is(unicode.Katakana, r) {
			i++
			continue
		}
		matched := ""
		for _, term := range dictionary {
			termRunes := []rune(term)
			if i+len(termRunes) <= len(runes) && string(runes[i:i+len(termRunes)]) == term {
				matched = term
				break
			}
		}
		if matched != "" {
			tokens = append(tokens, matched)
			i += len([]rune(matched))
			continue
		}
		if unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) {
			j := i
			for j < len(runes) && (unicode.Is(unicode.Hiragana, runes[j]) || unicode.Is(unicode.Katakana, runes[j])) {
				j++
			}
			tokens = append(tokens, string(runes[i:j]))
			i = j
			continue
		}
		tokens = append(tokens, string(r))
		i++
	}
	return tokens
}
