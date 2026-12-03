package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestFuseMergesDuplicateSnippets(t *testing.T) {
	corpus := mockCorpus("tenant-a", "v1")
	kw := keywordRecall("混合检索 融合", corpus)
	vec := vectorRecall("混合检索 融合", corpus)
	meta := metadataRecall("混合检索 融合", corpus)

	results := fuse(kw, vec, meta, Weights{Keyword: 0.4, Vector: 0.4, Metadata: 0.2})

	seen := map[string]bool{}
	prev := 2.0
	for _, r := range results {
		if seen[r.Snippet.ID] {
			t.Fatalf("片段 %s 重复出现，未先合并", r.Snippet.ID)
		}
		seen[r.Snippet.ID] = true
		if r.FusedScore > prev {
			t.Fatalf("结果未按融合得分降序排列")
		}
		prev = r.FusedScore
		if r.Explanation == "" {
			t.Fatalf("片段 %s 缺少分数解释", r.Snippet.ID)
		}
	}
	if len(results) == 0 {
		t.Fatal("融合结果为空")
	}
}

func TestWeightsValidate(t *testing.T) {
	if err := (Weights{0.4, 0.4, 0.2}).Validate(); err != nil {
		t.Fatalf("合法权重被拒绝: %v", err)
	}
	if err := (Weights{-1, 0, 0}).Validate(); err == nil {
		t.Fatal("负权重未被拒绝")
	}
	if err := (Weights{0, 0, 0}).Validate(); err == nil {
		t.Fatal("零权重和未被拒绝")
	}
}

func TestStoreKeepsOldRankingAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.json")
	s, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	entry := RankingEntry{
		Tenant: "t1", IndexVersion: "v1", Query: "q",
		Weights: Weights{0.4, 0.4, 0.2}, WeightSource: WeightSourceManual,
		CreatedAt: time.Now(),
	}
	if err := s.SaveRanking(entry); err != nil {
		t.Fatal(err)
	}
	entry.Weights = Weights{0.1, 0.8, 0.1}
	if err := s.SaveRanking(entry); err != nil {
		t.Fatal(err)
	}

	rankings := s.Rankings("t1", "v1")
	if len(rankings) != 2 {
		t.Fatalf("期望保留 2 条排名，实际 %d", len(rankings))
	}
	if !rankings[1].Superseded || rankings[0].Superseded {
		t.Fatal("旧排名应标记为已取代，新排名应保持当前")
	}

	reloaded, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Rankings("t1", "v1")) != 2 {
		t.Fatal("排名未持久化到 JSON 文件")
	}
	if got := reloaded.Rankings("other", "v1"); len(got) != 0 {
		t.Fatal("不同租户之间未隔离")
	}
}
