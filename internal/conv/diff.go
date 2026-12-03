package conv

import (
	"fmt"
	"strings"
)

// BuildDiff computes a line-level LCS diff between the pre-compression
// transcript render and the post-compression context render. It returns the
// structured operations, a unified-style text view and aggregate statistics.
func BuildDiff(before, after string, beforeTokens, afterTokens int) DiffReport {
	beforeLines := strings.Split(before, "\n")
	afterLines := strings.Split(after, "\n")
	ops := lineDiffOps(beforeLines, afterLines)

	stats := DiffStats{
		BeforeLines:  len(beforeLines),
		AfterLines:   len(afterLines),
		BeforeTokens: beforeTokens,
		AfterTokens:  afterTokens,
	}
	for _, op := range ops {
		switch op.Type {
		case OpEqual:
			stats.EqualLines++
		case OpInsert:
			stats.InsertedLines++
		case OpDelete:
			stats.DeletedLines++
		}
	}
	if beforeTokens > 0 {
		stats.ReductionPercent = round2(float64(beforeTokens-afterTokens) / float64(beforeTokens) * 100)
	}

	return DiffReport{
		Ops:     ops,
		Unified: renderUnified(beforeLines, afterLines, ops),
		Stats:   stats,
	}
}

// lineDiffOps runs the classic LCS dynamic program and backtracks into ordered
// diff operations with 1-based line numbers.
func lineDiffOps(a, b []string) []DiffOp {
	n, m := len(a), len(b)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := 1; i <= n; i++ {
		for j := 1; j <= m; j++ {
			if a[i-1] == b[j-1] {
				dp[i][j] = dp[i-1][j-1] + 1
			} else if dp[i-1][j] >= dp[i][j-1] {
				dp[i][j] = dp[i-1][j]
			} else {
				dp[i][j] = dp[i][j-1]
			}
		}
	}

	var reversed []DiffOp
	i, j := n, m
	for i > 0 || j > 0 {
		switch {
		case i > 0 && j > 0 && a[i-1] == b[j-1]:
			reversed = append(reversed, DiffOp{Type: OpEqual, BeforeNo: i, AfterNo: j, Text: a[i-1]})
			i--
			j--
		case j > 0 && (i == 0 || dp[i][j-1] >= dp[i-1][j]):
			reversed = append(reversed, DiffOp{Type: OpInsert, AfterNo: j, Text: b[j-1]})
			j--
		default:
			reversed = append(reversed, DiffOp{Type: OpDelete, BeforeNo: i, Text: a[i-1]})
			i--
		}
	}

	ops := make([]DiffOp, 0, len(reversed))
	for k := len(reversed) - 1; k >= 0; k-- {
		ops = append(ops, reversed[k])
	}
	return ops
}

func renderUnified(beforeLines, afterLines []string, ops []DiffOp) string {
	var b strings.Builder
	fmt.Fprintf(&b, "--- before compression (%d lines)\n", len(beforeLines))
	fmt.Fprintf(&b, "+++ after compression (%d lines)\n", len(afterLines))
	for _, op := range ops {
		switch op.Type {
		case OpEqual:
			b.WriteString(" " + op.Text + "\n")
		case OpInsert:
			b.WriteString("+" + op.Text + "\n")
		case OpDelete:
			b.WriteString("-" + op.Text + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func round2(v float64) float64 {
	return float64(int(v*100+0.5)) / 100
}
