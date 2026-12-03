// Package compress implements the deterministic, standard-library-only
// tiered text compression used by the budget gate.
//
// The compression is a clause-level relevance extraction: text is split into
// clauses at a fixed punctuation set (the delimiters are kept attached to the
// preceding clause), clauses are scored by overlap with the goal vocabulary,
// and the least relevant clauses are dropped until the remaining rune count
// fits the per-layer budget. The first clause is always retained so that
// header/title prefixes (for example "【硬约束 …】" or "验收要点：") survive.
// Every transformation is a pure function; the planner re-counts tokens with
// internal/token after each step.
package compress

import (
	"sort"
	"strings"
	"unicode/utf8"
)

// previewRunes is the maximum number of runes kept in a SHA/preview snippet.
const previewRunes = 80

// delimiters are the CJK/newline clause separators recognised by SplitClauses.
// ASCII , . : ; are additionally treated as separators (see isDelimiter).
var delimiters = []rune{'。', '！', '？', '；', '，', '、', '：', '\n'}

// fillerWords lists the redundant polite/connective phrases removed while
// tightening the current-goal statement. The order matches the audit ledger.
var fillerWords = []string{
	"请你尽可能", "麻烦你", "需要你", "尽量", "需要注意的是",
	"在这个过程中", "以便于我们", "进行", "谢谢",
}

// Runes returns the number of runes in text.
func Runes(text string) int { return utf8.RuneCountInString(text) }

func isDelimiter(r rune) bool {
	for _, d := range delimiters {
		if r == d {
			return true
		}
	}
	switch r {
	case ',', '.', ':', ';':
		return true
	default:
		return false
	}
}

// SplitClauses splits text into clauses while keeping each delimiter attached
// to the clause that precedes it.
func SplitClauses(text string) []string {
	clauses := make([]string, 0, strings.Count(text, "，")+1)
	var builder strings.Builder
	builder.Grow(len(text))
	for _, r := range text {
		builder.WriteRune(r)
		if isDelimiter(r) {
			clauses = append(clauses, builder.String())
			builder.Reset()
		}
	}
	if residual := builder.String(); residual != "" {
		clauses = append(clauses, residual)
	}
	return clauses
}

// Preview returns the audit preview for a text: at most previewRunes runes
// followed by an ellipsis when the text is longer.
func Preview(text string) string {
	runes := []rune(text)
	if len(runes) <= previewRunes {
		return text
	}
	return string(runes[:previewRunes]) + "…"
}

func isASCIIAlnum(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

// asciiWords returns the lower-cased maximal ASCII alphanumeric runs of text.
func asciiWords(text string) []string {
	words := make([]string, 0)
	var current strings.Builder
	flush := func() {
		if current.Len() > 0 {
			words = append(words, strings.ToLower(current.String()))
			current.Reset()
		}
	}
	for _, r := range text {
		if isASCIIAlnum(r) {
			current.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return words
}

// Vocabulary builds the relevance keyword set from the goal source texts.
// Only deterministic ASCII token overlap drives clause scoring in this
// offline heuristic; CJK text is handled by clause selection and rune budgets.
func Vocabulary(texts []string) map[string]bool {
	vocab := make(map[string]bool)
	for _, text := range texts {
		for _, word := range asciiWords(text) {
			vocab[word] = true
		}
	}
	return vocab
}

// scoreClause counts how many ASCII keyword runs of the clause occur in the
// goal vocabulary. Each maximal ASCII run is scored independently.
func scoreClause(clause string, vocab map[string]bool) int {
	score := 0
	for _, word := range asciiWords(clause) {
		if vocab[word] {
			score++
		}
	}
	return score
}

// clipRunes truncates text to at most limit runes.
func clipRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

// BudgetForRatio derives a rune budget by applying ratio to the rune count
// and truncating toward zero (for example 195*0.55 -> 107).
func BudgetForRatio(runeCount int, ratio float64) int {
	return int(float64(runeCount) * ratio)
}

// normalizePunctuation collapses runs of the same punctuation mark so that
// phrase removal cannot leave repeated separators such as "，，，".
func normalizePunctuation(text string) string {
	var builder strings.Builder
	builder.Grow(len(text))
	var last rune
	haveLast := false
	for _, r := range text {
		if haveLast && r == last && isPunctuation(r) {
			continue
		}
		builder.WriteRune(r)
		last = r
		haveLast = true
	}
	return builder.String()
}

func isPunctuation(r rune) bool {
	return isDelimiter(r) || strings.ContainsRune("（）【】《》“”‘’、。！？；：，…—·", r)
}

// TightenGoalStatement removes redundant filler phrases from the current goal
// statement and normalizes the punctuation left behind.
func TightenGoalStatement(statement string) string {
	result := statement
	for _, filler := range fillerWords {
		result = strings.ReplaceAll(result, filler, "")
	}
	return normalizePunctuation(result)
}

// Extract performs goal-relevance clause extraction with a hard rune budget.
// The returned text is the concatenation of the retained clauses in their
// original order; the first clause is always retained.
func Extract(text string, limit int, vocab map[string]bool) string {
	if limit <= 0 {
		return ""
	}
	if Runes(text) <= limit {
		return text
	}
	clauses := SplitClauses(text)
	if len(clauses) <= 1 {
		return clipRunes(text, limit)
	}
	lengths := make([]int, len(clauses))
	total := 0
	scores := make([]int, len(clauses))
	for i, clause := range clauses {
		lengths[i] = Runes(clause)
		total += lengths[i]
		scores[i] = scoreClause(clause, vocab)
	}
	if total <= limit {
		return text
	}
	order := make([]int, len(clauses))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(p, q int) bool {
		a, b := order[p], order[q]
		if scores[a] != scores[b] {
			return scores[a] < scores[b]
		}
		if lengths[a] != lengths[b] {
			return lengths[a] > lengths[b]
		}
		return a > b
	})
	kept := make([]bool, len(clauses))
	for i := range kept {
		kept[i] = true
	}
	used := total
	for _, idx := range order {
		if used <= limit {
			break
		}
		if idx == 0 {
			continue
		}
		kept[idx] = false
		used -= lengths[idx]
	}
	var builder strings.Builder
	for i, clause := range clauses {
		if kept[i] {
			builder.WriteString(clause)
		}
	}
	return builder.String()
}
