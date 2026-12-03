package conv

import (
	"unicode"
	"unicode/utf8"
)

// DefaultBudgetLimit is the demonstrative token budget for the mock scenario.
// The fixture conversation is sized to cross DefaultTriggerRatio of it.
const (
	DefaultBudgetLimit      = 1800
	DefaultTriggerRatio     = 0.8
	DefaultRecentToolWindow = 3
	DefaultRecentTailWindow = 6
)

// EstimateTokens returns a deterministic, dependency-free token estimate:
//   - CJK and other wide scripts count one token per rune;
//   - contiguous runs of latin letters/digits count as one word token;
//   - each other visible punctuation rune counts as one token;
//   - whitespace is ignored.
//
// It is intentionally simple and reproducible; it is a budget meter, not a
// production tokenizer.
func EstimateTokens(s string) int {
	tokens := 0
	inWord := false
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			inWord = false
		case isWideScriptRune(r):
			if inWord {
				tokens++ // close a pending latin word before the wide rune
				inWord = false
			}
			tokens++
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if !inWord {
				tokens++
				inWord = true
			}
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			inWord = false
			tokens++
		default:
			if r != utf8.RuneError {
				tokens++
			}
		}
	}
	return tokens
}

// isWideScriptRune reports whether r belongs to a CJK / Hangul / Kana block that
// is naturally counted per character in token budgets.
func isWideScriptRune(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r)
}

// NewBudget builds a Budget with the derived threshold. Ratio is clamped to
// [0.05, 1] to avoid degenerate thresholds.
func NewBudget(limit int, ratio float64, usedTokens int) Budget {
	if limit <= 0 {
		limit = DefaultBudgetLimit
	}
	if ratio <= 0 || ratio > 1 {
		ratio = DefaultTriggerRatio
	}
	threshold := int(float64(limit)*ratio + 0.5)
	if threshold < 1 {
		threshold = 1
	}
	return Budget{
		Limit:        limit,
		TriggerRatio: ratio,
		UsedTokens:   usedTokens,
		Threshold:    threshold,
	}
}

// ConversationTokens sums EstimateTokens over all message contents.
func ConversationTokens(messages []Message) int {
	total := 0
	for _, m := range messages {
		total += EstimateTokens(m.Content)
	}
	return total
}
