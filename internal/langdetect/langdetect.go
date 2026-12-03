// Package langdetect identifies a small set of languages using only the
// Go standard library (unicode script ranges plus stopword scoring).
//
// It intentionally avoids external ML models: detection is deterministic and
// good enough for the bilingual retrieval demo. Question language, document
// language and glossary languages all go through this same package so the
// three concerns stay explicitly separate in the rest of the codebase.
package langdetect

import (
	"strings"
	"unicode"
)

// Code is a BCP 47-ish language tag.
type Code string

const (
	Unknown  Code = "und"
	English  Code = "en"
	Chinese  Code = "zh"
	Japanese Code = "ja"
	Korean   Code = "ko"
	French   Code = "fr"
	German   Code = "de"
	Spanish  Code = "es"
	Russian  Code = "ru"
	Arabic   Code = "ar"
	Hindi    Code = "hi"
	Greek    Code = "el"
	Thai     Code = "th"
)

// latinStopwords maps a language to lowercase tokens that strongly suggest it.
var latinStopwords = map[Code][]string{
	English: {"the", "and", "is", "of", "to", "in", "for", "with", "how", "what", "why", "does", "storage"},
	French:  {"le", "la", "les", "des", "une", "un", "est", "que", "pour", "comment", "avec", "dans"},
	German:  {"der", "die", "das", "und", "ist", "ein", "eine", "wie", "mit", "nicht", "werden"},
	Spanish: {"el", "los", "las", "una", "uno", "es", "que", "para", "como", "con", "por"},
}

// cjkHintTokens are full strings whose presence is a strong language hint.
var cjkHintTokens = map[string]Code{
	"的": Chinese, "了": Chinese, "是": Chinese, "在": Chinese, "和": Chinese,
	"如何": Chinese, "什么": Chinese, "为什么": Chinese,
	"の": Japanese, "です": Japanese, "ます": Japanese, "は": Japanese,
	"が": Japanese, "を": Japanese,
	"합니다": Korean, "은": Korean, "는": Korean, "이": Korean,
}

// Detect returns the most likely language of text, or Unknown when the text
// has no recognizable script content.
func Detect(text string) Code {
	if strings.TrimSpace(text) == "" {
		return Unknown
	}

	var counts = map[string]int{}
	var total int
	for _, r := range text {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsDigit(r) {
			continue
		}
		total++
		switch {
		case unicode.Is(unicode.Han, r):
			counts["han"]++
		case unicode.Is(unicode.Hiragana, r), unicode.Is(unicode.Katakana, r):
			counts["kana"]++
		case unicode.Is(unicode.Hangul, r):
			counts["hangul"]++
		case unicode.Is(unicode.Cyrillic, r):
			counts["cyrillic"]++
		case unicode.Is(unicode.Arabic, r):
			counts["arabic"]++
		case unicode.Is(unicode.Devanagari, r):
			counts["devanagari"]++
		case unicode.Is(unicode.Greek, r):
			counts["greek"]++
		case unicode.Is(unicode.Thai, r):
			counts["thai"]++
		case r <= 0x024F && unicode.IsLetter(r):
			counts["latin"]++
		}
	}
	if total == 0 {
		return Unknown
	}

	// Kana is unambiguous: Japanese.
	if counts["kana"] > 0 {
		return Japanese
	}
	if counts["hangul"] > 0 {
		return Korean
	}
	if counts["cyrillic"]*2 >= total {
		return Russian
	}
	if counts["arabic"]*2 >= total {
		return Arabic
	}
	if counts["devanagari"] > 0 {
		return Hindi
	}
	if counts["greek"] > 0 {
		return Greek
	}
	if counts["thai"] > 0 {
		return Thai
	}
	if counts["han"] > 0 {
		return detectCJK(text)
	}
	if counts["latin"] > 0 {
		return detectLatin(text)
	}
	return Unknown
}

// detectCJK disambiguates Han-only text. Pure Han defaults to Chinese;
// Japanese-specific hint tokens flip it to Japanese.
func detectCJK(text string) Code {
	for hint, code := range cjkHintTokens {
		if code == Japanese && strings.Contains(text, hint) {
			return Japanese
		}
	}
	for hint, code := range cjkHintTokens {
		if code == Chinese && strings.Contains(text, hint) {
			return Chinese
		}
	}
	return Chinese
}

// detectLatin scores Latin-script text against small stopword sets.
func detectLatin(text string) Code {
	lower := strings.ToLower(text)
	tokens := strings.FieldsFunc(lower, func(r rune) bool {
		return !unicode.IsLetter(r)
	})
	scores := map[Code]int{}
	for _, token := range tokens {
		for code, words := range latinStopwords {
			for _, word := range words {
				if token == word {
					scores[code] += 2
				}
			}
		}
	}
	var best Code
	bestScore := 0
	for code, score := range scores {
		if score > bestScore {
			best, bestScore = code, score
		}
	}
	if best != "" {
		return best
	}
	// No stopword hit: assume English, the default Latin language.
	return English
}

// Label returns a human-readable English label for a code.
func (c Code) Label() string {
	switch c {
	case English:
		return "English"
	case Chinese:
		return "Chinese"
	case Japanese:
		return "Japanese"
	case Korean:
		return "Korean"
	case French:
		return "French"
	case German:
		return "German"
	case Spanish:
		return "Spanish"
	case Russian:
		return "Russian"
	case Arabic:
		return "Arabic"
	case Hindi:
		return "Hindi"
	case Greek:
		return "Greek"
	case Thai:
		return "Thai"
	default:
		return "Unknown"
	}
}
