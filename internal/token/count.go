// Package token estimates token counts using only the Go 1.24
// standard library (unicode, bufio, strings).
package token

import (
	"bufio"
	"strings"
	"unicode"
)

// Count estimates the number of tokens in text without external
// tokenizer dependencies.
//
// Rule, implemented entirely with stdlib primitives:
//   - each contiguous run of ASCII letters or digits counts as one token;
//   - each non-ASCII letter (for example a CJK ideograph) counts as
//     one token;
//   - each other non-space rune (punctuation, symbol, ...) counts as
//     one token;
//   - whitespace is skipped.
func Count(text string) int {
	scanner := bufio.NewScanner(strings.NewReader(text))
	scanner.Split(bufio.ScanRunes)

	tokens := 0
	inWord := false
	for scanner.Scan() {
		r := []rune(scanner.Text())[0]
		switch {
		case unicode.IsSpace(r):
			inWord = false
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			if !inWord {
				tokens++
				inWord = true
			}
		default:
			tokens++
			inWord = false
		}
	}
	return tokens
}
