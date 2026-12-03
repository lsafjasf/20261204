// Package token provides the deterministic token estimator used by the
// context budget gate. It is a deliberately simple, reproducible counter:
// whitespace is skipped, every maximal run of ASCII letters/digits counts
// as one token, and every other rune (CJK characters, kana, hangul and each
// punctuation mark) counts as one token.
//
// The estimator is a pure function of the input text: the same text always
// produces the same number, which makes the budget ledger and the compression
// snapshots auditable across runs.
package token

import (
	"bufio"
	"strings"
	"unicode"
)

// Estimate returns the deterministic token count for text.
func Estimate(text string) int {
	count := 0
	inASCIIRun := false
	scanner := bufio.NewScanner(strings.NewReader(text))
	scanner.Split(bufio.ScanRunes)
	for scanner.Scan() {
		r := []rune(scanner.Text())[0]
		switch {
		case unicode.IsSpace(r):
			inASCIIRun = false
		case isASCIIAlnum(r):
			if !inASCIIRun {
				count++
				inASCIIRun = true
			}
		default:
			count++
			inASCIIRun = false
		}
	}
	return count
}

func isASCIIAlnum(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

// RuneCount returns the number of runes in text.
func RuneCount(text string) int {
	return len([]rune(text))
}
