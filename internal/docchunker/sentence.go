package docchunker

import (
	"strings"
	"unicode/utf8"
)

// Sentence terminators for Latin scripts and CJK punctuation.
var terminators = map[rune]bool{
	'.': true, '!': true, '?': true,
	'。': true, '！': true, '？': true,
	'…': true,
}

// trailingClosers may follow a terminator without ending the sentence later.
var trailingClosers = map[rune]bool{
	'"': true, '\'': true, ')': true, ']': true,
	'”': true, '’': true, '）': true, '】': true, '」': true, '』': true,
}

func isByteSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

// splitSentences turns a paragraph region [baseOffset, baseOffset+len(text))
// into sentence blocks while preserving exact source coordinates.
func splitSentences(doc *Document, text string, baseOffset int) []Block {
	out := []Block{}
	protected := abbreviationDots(text)
	start := 0
	for start < len(text) {
		for start < len(text) && isByteSpace(text[start]) {
			start++
		}
		if start >= len(text) {
			break
		}
		end := sentenceEnd(text, start, protected)
		if end < 0 {
			end = len(text)
		}
		out = append(out, Block{
			Kind: KindSentence,
			Text: text[start:end],
			Span: doc.SpanOf(baseOffset+start, baseOffset+end),
		})
		start = end
	}
	return out
}

// sentenceEnd returns the exclusive end index of the sentence beginning at
// from, or -1 when no terminator is present. Dots in the protected set belong
// to known abbreviations and never terminate a sentence.
func sentenceEnd(text string, from int, protected map[int]bool) int {
	for i := from; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		if !terminators[r] {
			i += size
			continue
		}
		if r == '.' && (protected[i] || isAbbreviation(text, i)) {
			i += size
			continue
		}
		end := i + size
		for end < len(text) {
			cr, cs := utf8.DecodeRuneInString(text[end:])
			if !trailingClosers[cr] {
				break
			}
			end += cs
		}
		return end
	}
	return -1
}

// abbreviationDots returns the byte offsets of every dot that participates
// in a known abbreviation (including inner dots such as the first of "e.g.").
func abbreviationDots(text string) map[int]bool {
	dots := map[int]bool{}
	tokenStart := 0
	for i := 0; i <= len(text); i++ {
		if i < len(text) && !isByteSpace(text[i]) {
			continue
		}
		token := strings.ToLower(text[tokenStart:i])
		if abbrSet[token] {
			for j := tokenStart; j < i; j++ {
				if text[j] == '.' {
					dots[j] = true
				}
			}
		}
		tokenStart = i + 1
	}
	return dots
}

func isAbbreviation(text string, dot int) bool {
	wordStart := dot
	for wordStart > 0 && !isByteSpace(text[wordStart-1]) {
		wordStart--
	}
	word := strings.ToLower(text[wordStart : dot+1])
	if abbrSet[word] {
		return true
	}
	// Multi-dot abbreviations such as "e.g." may be split at an inner dot.
	// Try every dotted prefix ending at this dot.
	for i := wordStart; i < dot; i++ {
		if text[i] != '.' {
			continue
		}
		candidate := strings.ToLower(text[i+1 : dot+1])
		if abbrSet[candidate] {
			return true
		}
	}
	return false
}
