// Package retrieval implements the cross-language search flow.
//
// The three language concerns stay separate end to end:
//   - question language: detected from (or explicitly given for) the query
//   - document language: stored per document in the corpus
//   - glossary languages: term/source/target triples in the glossary
//
// Translation rewrites feed recall only. Every returned document keeps its
// original title, content and source link.
package retrieval

import (
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"xling/internal/glossary"
	"xling/internal/langdetect"
	"xling/internal/mock"
	"xling/internal/termlock"
)

// MatchTerm explains why a term matched a document.
type MatchTerm struct {
	Term     string          `json:"term"`
	Language langdetect.Code `json:"language"`
	Origin   string          `json:"origin"` // "original" or "rewrite:<target>"
}

// Result is one recalled document. Content fields are always the originals.
type Result struct {
	Document mock.Document `json:"document"`
	Score    int           `json:"score"`
	Matches  []MatchTerm   `json:"matches"`
}

// Response is the full search response consumed by the web UI.
type Response struct {
	QueryID          string                   `json:"queryId"`
	Query            string                   `json:"query"`
	QuestionLanguage langdetect.Code          `json:"questionLanguage"`
	GlossaryVersion  string                   `json:"glossaryVersion"`
	Rewrite          mock.Rewrite             `json:"rewrite"`
	Results          []Result                 `json:"results"`
	Conflicts        []glossary.Conflict      `json:"conflicts"`
	ActiveLocks      []termlock.View          `json:"activeLocks"`
	LowConfidence    []mock.LowConfidenceItem `json:"lowConfidence"`
	RanAt            time.Time                `json:"ranAt"`
	RerunOf          string                   `json:"rerunOf,omitempty"`
}

type storedQuery struct {
	Query    string            `json:"query"`
	Language langdetect.Code   `json:"language"`
	Targets  []langdetect.Code `json:"targets"`
}

// Engine holds the corpus, glossary snapshot, lock store and query history.
type Engine struct {
	mu         sync.RWMutex
	corpus     []mock.Document
	glossary   glossary.Versioned
	locks      *termlock.Store
	translator *mock.Translator
	history    map[string]storedQuery
	counter    int
}

// New assembles an engine.
func New(corpus []mock.Document, g glossary.Versioned, locks *termlock.Store) *Engine {
	return &Engine{
		corpus:     corpus,
		glossary:   g,
		locks:      locks,
		translator: mock.NewTranslator(g, locks),
		history:    map[string]storedQuery{},
	}
}

// Search runs one cross-language query.
func (e *Engine) Search(query string, language langdetect.Code, targets []langdetect.Code, now time.Time) Response {
	if language == "" || language == langdetect.Unknown {
		language = langdetect.Detect(query)
	}
	targets = normalizeTargets(targets, e.corpus, language)

	e.mu.Lock()
	e.counter++
	queryID := encodeID(e.counter)
	e.history[queryID] = storedQuery{Query: query, Language: language, Targets: targets}
	e.mu.Unlock()

	return e.run(queryID, query, language, targets, now, "")
}

// Rerun re-executes a previously stored query, picking up any glossary or
// lock changes made since the first run.
func (e *Engine) Rerun(queryID string, now time.Time) (Response, bool) {
	e.mu.RLock()
	stored, ok := e.history[queryID]
	e.mu.RUnlock()
	if !ok {
		return Response{}, false
	}

	e.mu.Lock()
	e.counter++
	newID := encodeID(e.counter)
	e.history[newID] = stored
	e.mu.Unlock()

	resp := e.run(newID, stored.Query, stored.Language, stored.Targets, now, queryID)
	return resp, true
}

// History returns stored query ids in run order.
func (e *Engine) History() []string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	ids := make([]string, 0, len(e.history))
	for id := range e.history {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func (e *Engine) run(queryID, query string, language langdetect.Code, targets []langdetect.Code, now time.Time, rerunOf string) Response {
	rewrite := e.translator.Rewrite(query, language, targets)

	originalTerms := termsForLanguage(query, language)
	rewriteTerms := map[langdetect.Code][]string{}
	for target, text := range rewrite.ByTarget {
		rewriteTerms[target] = termsForLanguage(text, target)
	}

	results := e.recall(language, originalTerms, rewriteTerms)

	return Response{
		QueryID:          queryID,
		Query:            query,
		QuestionLanguage: language,
		GlossaryVersion:  e.glossary.Version,
		Rewrite:          rewrite,
		Results:          results,
		Conflicts:        e.glossary.Conflicts(),
		ActiveLocks:      e.locks.List(e.glossary.Version),
		LowConfidence:    rewrite.LowConfidence,
		RanAt:            now,
		RerunOf:          rerunOf,
	}
}

func (e *Engine) recall(source langdetect.Code, originalTerms []string, rewriteTerms map[langdetect.Code][]string) []Result {
	var results []Result
	for _, doc := range e.corpus {
		score := 0
		var matches []MatchTerm
		if doc.Language == source {
			added, extra := scoreTerms(doc, originalTerms, source, "original")
			score += added
			matches = append(matches, extra...)
		}
		for target, terms := range rewriteTerms {
			if doc.Language != target {
				continue
			}
			realTerms := make([]string, 0, len(terms))
			for _, term := range terms {
				if !isMockFallback(term) {
					realTerms = append(realTerms, term)
				}
			}
			added, extra := scoreTerms(doc, realTerms, target, "rewrite:"+string(target))
			score += added
			matches = append(matches, extra...)
		}
		if score > 0 {
			results = append(results, Result{Document: doc, Score: score, Matches: dedupeMatches(matches)})
		}
	}

	sort.SliceStable(results, func(i, j int) bool {
		if results[i].Score != results[j].Score {
			return results[i].Score > results[j].Score
		}
		return results[i].Document.ID < results[j].Document.ID
	})
	return results
}

// scoreTerms scores one term group against one document. CJK terms use
// substring containment (so kana words and multi-character terms match);
// other scripts use exact token membership. Single-rune CJK terms only score
// together with a multi-rune term hit, which avoids matching unrelated words
// that share one character.
func scoreTerms(doc mock.Document, terms []string, language langdetect.Code, origin string) (int, []MatchTerm) {
	content := doc.Title + " " + doc.Content
	cjk := language == langdetect.Chinese || language == langdetect.Japanese
	singleRuneHits := map[string]bool{}
	var multiMatches []MatchTerm
	score := 0
	hasMultiHit := false
	for _, term := range distinct(terms) {
		termRunes := []rune(term)
		if cjk && len(termRunes) > 1 {
			if strings.Contains(content, term) {
				hasMultiHit = true
				score += 2
				if strings.Contains(doc.Title, term) {
					score++
				}
				multiMatches = append(multiMatches, MatchTerm{Term: term, Language: language, Origin: origin})
			}
			continue
		}
		if !termMatches(content, term, cjk) {
			continue
		}
		if cjk && len(termRunes) == 1 {
			singleRuneHits[term] = true
			continue
		}
		hasMultiHit = true
		score += 2
		if termMatches(doc.Title, term, cjk) {
			score++
		}
		multiMatches = append(multiMatches, MatchTerm{Term: term, Language: language, Origin: origin})
	}

	if hasMultiHit || len(singleRuneHits) >= 2 {
		for term := range singleRuneHits {
			score += 2
			if termMatches(doc.Title, term, cjk) {
				score++
			}
			multiMatches = append(multiMatches, MatchTerm{Term: term, Language: language, Origin: origin})
		}
	}
	return score, multiMatches
}

func termMatches(text, term string, cjk bool) bool {
	if cjk {
		return strings.Contains(text, term)
	}
	for _, token := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r)
	}) {
		if token == term {
			return true
		}
	}
	return false
}

func distinct(terms []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(terms))
	for _, term := range terms {
		if !seen[term] {
			seen[term] = true
			out = append(out, term)
		}
	}
	return out
}

func dedupeMatches(matches []MatchTerm) []MatchTerm {
	seen := map[MatchTerm]bool{}
	out := make([]MatchTerm, 0, len(matches))
	for _, match := range matches {
		if seen[match] {
			continue
		}
		seen[match] = true
		out = append(out, match)
	}
	return out
}

func isMockFallback(term string) bool {
	return strings.HasPrefix(term, "mock:")
}

func normalizeTargets(requested []langdetect.Code, corpus []mock.Document, source langdetect.Code) []langdetect.Code {
	available := map[langdetect.Code]bool{}
	for _, doc := range corpus {
		if doc.Language != source {
			available[doc.Language] = true
		}
	}
	var targets []langdetect.Code
	seen := map[langdetect.Code]bool{}
	for _, target := range requested {
		if available[target] && !seen[target] {
			targets = append(targets, target)
			seen[target] = true
		}
	}
	if len(targets) == 0 {
		for target := range available {
			targets = append(targets, target)
		}
		sort.Slice(targets, func(i, j int) bool { return targets[i] < targets[j] })
	}
	return targets
}

func encodeID(n int) string {
	const alphabet = "0123456789abcdefghijklmnopqrstuvwxyz"
	if n == 0 {
		return "q0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{alphabet[n%36]}, digits...)
		n /= 36
	}
	return "q" + string(digits)
}

// termsForLanguage normalizes text into comparable terms using only stdlib
// unicode helpers: latin words are lowercased; CJK text keeps glossary
// matching simple by splitting into Han runes plus contiguous kana.
func termsForLanguage(text string, language langdetect.Code) []string {
	if language == langdetect.Chinese || language == langdetect.Japanese {
		return cjkTerms(text)
	}
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r)
	})
}

func cjkTerms(text string) []string {
	var terms []string
	var kana []rune
	flush := func() {
		if len(kana) > 0 {
			terms = append(terms, string(kana))
			kana = nil
		}
	}
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Han, r):
			flush()
			terms = append(terms, string(r))
		case unicode.Is(unicode.Hiragana, r), unicode.Is(unicode.Katakana, r):
			kana = append(kana, r)
		default:
			flush()
		}
	}
	flush()
	return terms
}
