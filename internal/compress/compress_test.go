package compress

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func sha256Hex(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func TestTightenGoalStatementMatchesAuditGolden(t *testing.T) {
	statement := "请你尽可能地帮助我，在这个过程中，需要注意的是，请尽量把下面的上下文按照锁定内容、当前目标和历史摘要三个层级进行分级压缩，以便于我们在模型窗口内完成一次完整的预算校验；我们需要你能够重新估算 Token，并把压缩快照与超限来源放回 JSON 文件，同时由输出呈现预算页。麻烦你了，谢谢！"
	got := TightenGoalStatement(statement)

	if Runes(got) != 107 {
		t.Fatalf("rune count = %d, want 107", Runes(got))
	}
	if got != "地帮助我，请把下面的上下文按照锁定内容、当前目标和历史摘要三个层级分级压缩，在模型窗口内完成一次完整的预算校验；我们能够重新估算 Token，并把压缩快照与超限来源放回 JSON 文件，同时由输出呈现预算页。了，！" {
		t.Fatalf("tightened text mismatch:\n%s", got)
	}
	const wantSHA = "8ad3cbc2120ba1feb578fcadce97f8f65414f2149adb6fd039fccb5e9e6e125b"
	if sum := sha256Hex(got); sum != wantSHA {
		t.Fatalf("sha256 = %s, want %s", sum, wantSHA)
	}
}

func TestPreviewTruncatesAt80Runes(t *testing.T) {
	text := "一二三四五六七八九十" // 10 runes
	if got := Preview(text); got != text {
		t.Fatalf("short preview changed: %q", got)
	}
	long := ""
	for i := 0; i < 100; i++ {
		long += "字"
	}
	got := Preview(long)
	if Runes(got) != 81 {
		t.Fatalf("preview runes = %d, want 81 (80 + ellipsis)", Runes(got))
	}
	if got[len(got)-3:] != "…" {
		t.Fatalf("preview should end with ellipsis: %q", got)
	}
}

func TestSplitClausesKeepsDelimiters(t *testing.T) {
	clauses := SplitClauses("甲，乙；丙。丁")
	want := []string{"甲，", "乙；", "丙。", "丁"}
	if len(clauses) != len(want) {
		t.Fatalf("clauses = %v, want %v", clauses, want)
	}
	for i := range want {
		if clauses[i] != want[i] {
			t.Fatalf("clause %d = %q, want %q (all: %v)", i, clauses[i], want[i], clauses)
		}
	}
}

func TestBudgetForRatio(t *testing.T) {
	cases := map[int]int{195: 107, 288: 158, 197: 108, 295: 162, 175: 96, 440: 242}
	for runes, want := range cases {
		if got := BudgetForRatio(runes, 0.55); got != want {
			t.Fatalf("BudgetForRatio(%d, 0.55) = %d, want %d", runes, got, want)
		}
	}
}

func TestExtractNeverDropsFirstClauseAndHonoursBudget(t *testing.T) {
	// Eight equal-length clauses; the index tie-break drops the highest
	// indices first while clause 0 is always retained.
	text := "甲测试句，乙测试句，丙测试句，丁测试句，戊测试句，己测试句，庚测试句，辛测试句，"
	vocab := Vocabulary([]string{"预算闸门"})
	got := Extract(text, 22, vocab)
	want := "甲测试句，乙测试句，丙测试句，丁测试句，"
	if got != want {
		t.Fatalf("extract = %q, want %q", got, want)
	}
	if Runes(got) > 22 {
		t.Fatalf("extracted runes %d exceed budget 22", Runes(got))
	}
}

func TestExtractReturnsTextWhenBudgetCoversIt(t *testing.T) {
	text := "很短的文本。"
	if got := Extract(text, 100, nil); got != text {
		t.Fatalf("Extract should return the original text, got %q", got)
	}
}
