package budget

import (
	"crypto/sha256"
	"encoding/hex"
	"unicode/utf8"

	"example.com/modelbudget/internal/tokenizer"
)

func extractFragments(pieces []inputPiece, allowance int, tok *tokenizer.Tokenizer) []Fragment {
	used := 0
	fragments := make([]Fragment, 0)

	for _, piece := range pieces {
		cost := piece.contentTokens + piece.extraTokens
		if piece.fixed || piece.text == "" {
			used += cost
			continue
		}
		if used >= allowance {
			fragments = append(fragments, makeFragment(piece.path, piece.text, piece.contentTokens))
			used += cost
			continue
		}
		if used+cost <= allowance {
			used += cost
			continue
		}

		contentBudget := allowance - used - piece.extraTokens
		fit := fittingPrefix(tok, piece.text, contentBudget)
		if fit <= 0 {
			fragments = append(fragments, makeFragment(piece.path, piece.text, piece.contentTokens))
			used += cost
			continue
		}
		if fit >= len(piece.text) {
			// The text itself fits; framing overhead pushed it over.
			used += cost
			continue
		}

		prefixTokens := tok.Count(piece.text[:fit]).Tokens
		suffix := piece.text[fit:]
		suffixCount := tok.Count(suffix)
		fragments = append(fragments, makeFragment(piece.path, suffix, suffixCount.Tokens))
		used += prefixTokens + piece.extraTokens
		if used > allowance {
			used = allowance
		}
	}
	return fragments
}

// fittingPrefix returns a byte length of text whose token estimate is <= budget.
// If the input is valid UTF-8, the returned boundary is moved back to a rune
// boundary so persisted fragments never start with half a character.
func fittingPrefix(tok *tokenizer.Tokenizer, text string, budget int) int {
	if budget <= 0 || len(text) == 0 {
		return 0
	}
	validUTF8 := utf8.ValidString(text)
	lo, hi := 0, len(text)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if tok.Count(text[:mid]).Tokens <= budget {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	if validUTF8 && lo > 0 && lo < len(text) {
		for lo > 0 && !utf8.RuneStart(text[lo]) {
			lo--
		}
	}
	return lo
}

func makeFragment(path, text string, tokens int) Fragment {
	sum := sha256.Sum256([]byte(path + "\x00" + text))
	hash := hex.EncodeToString(sum[:])
	return Fragment{
		ID:      "frag_" + hash[:24],
		Path:    path,
		Reason:  "context_window_exceeded",
		Text:    text,
		Preview: preview(text, 160),
		Tokens:  tokens,
		Bytes:   len(text),
		SHA256:  hash,
	}
}

func preview(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "..."
}
