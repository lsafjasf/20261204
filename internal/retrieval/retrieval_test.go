package retrieval

import "testing"

func TestTokenizeCJKAndLatin(t *testing.T) {
	tokens := Tokenize("Go 内存 OOM 排查")
	joined := ""
	for _, token := range tokens {
		joined += token + "|"
	}
	for _, want := range []string{"go", "内", "存", "oom", "排", "查"} {
		if !contains(tokens, want) {
			t.Fatalf("分词结果 %v 缺少 %q", tokens, want)
		}
	}
}

func TestBM25RanksRelevantDocFirst(t *testing.T) {
	index := NewIndex(Corpus)
	results := index.Search("OOMKilled 容器 内存", SearchOptions{TopK: 3})
	if len(results) == 0 {
		t.Fatal("期望至少召回一条结果")
	}
	if results[0].DocID != "doc-005" {
		t.Fatalf("期望最相关文档 doc-005，实际 %s", results[0].DocID)
	}
}

func TestQueryExpansionIncreasesRecall(t *testing.T) {
	index := NewIndex(Corpus)
	base := index.Search("性能", SearchOptions{TopK: 8})
	expanded := index.Search("性能", SearchOptions{TopK: 8, ExpandQuery: true, RawQuery: "性能"})
	if len(expanded) <= len(base) {
		t.Fatalf("扩展后召回应增加，base=%d expanded=%d", len(base), len(expanded))
	}
}

func TestConfidenceRange(t *testing.T) {
	index := NewIndex(Corpus)
	results := index.Search("退款 到账", SearchOptions{TopK: 5})
	reranked := NewReranker(index, false).Rerank("退款 到账", results)
	confidence := Confidence(reranked, len(Tokenize("退款 到账")))
	if confidence < 0 || confidence > 1 {
		t.Fatalf("置信度越界: %f", confidence)
	}
	if confidence < 0.5 {
		t.Fatalf("高相关查询置信度过低: %f", confidence)
	}
}

func TestConfidenceEmptyInput(t *testing.T) {
	if got := Confidence(nil, 3); got != 0 {
		t.Fatalf("空候选置信度应为 0，实际 %f", got)
	}
}

func contains(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}
