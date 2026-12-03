package ingest

import (
	"testing"

	"factcheck/internal/model"
)

func TestTokenize(t *testing.T) {
	tokens := Tokenize("Go 1.24 新增 crypto/sha3 包")
	want := map[string]bool{"go": true, "1.": false, "crypto": true, "sha3": true, "新增": true, "包": false}
	for term, expect := range want {
		got := contains(tokens, term)
		if got != expect {
			t.Errorf("Tokenize 包含 %q = %v，期望 %v（全部 token: %v）", term, got, expect, tokens)
		}
	}
}

func TestAlignPicksBestSnippet(t *testing.T) {
	snippets := []model.Snippet{
		{ID: "S1", Text: "Go 1.24 新增 crypto/sha3 包，提供 SHA3-256 哈希"},
		{ID: "S2", Text: "os 包没有移除，新增 os.Root 类型"},
	}
	got := Align("Go 1.24 新增 crypto/sha3 包", snippets)
	if len(got) != 1 || got[0] != "S1" {
		t.Fatalf("期望对齐 [S1]，实际 %v", got)
	}
}

func TestAlignUncoveredWhenOverlapWeak(t *testing.T) {
	snippets := []model.Snippet{
		{ID: "S1", Text: "Go 1.24 新增 crypto/sha3 包，提供 SHA3-256 哈希"},
	}
	if got := Align("Go 标准库内置生产级向量数据库驱动", snippets); len(got) != 0 {
		t.Fatalf("弱重叠不应产生对齐，实际 %v", got)
	}
}

func TestFingerprintChangesWithSnippetText(t *testing.T) {
	sn := []model.Snippet{{ID: "S1", Text: "原始片段文本"}}
	fp1 := Fingerprint("某条主张", sn)
	sn[0].Text = "修改后的片段文本"
	fp2 := Fingerprint("某条主张", sn)
	if fp1 == fp2 {
		t.Fatal("片段文本变化后指纹应当改变")
	}
	if len(fp1) != 64 {
		t.Fatalf("SHA3-256 指纹应为 64 个十六进制字符，实际 %d", len(fp1))
	}
}

func contains(haystack []string, needle string) bool {
	for _, item := range haystack {
		if item == needle {
			return true
		}
	}
	return false
}
