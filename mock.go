package main

import (
	"fmt"
	"hash/fnv"
)

// Snippet 是语料中的一条可检索片段。
type Snippet struct {
	ID           string   `json:"id"`
	Tenant       string   `json:"tenant"`
	IndexVersion string   `json:"indexVersion"`
	Title        string   `json:"title"`
	Content      string   `json:"content"`
	Tags         []string `json:"tags"`
	Category     string   `json:"category"`
}

// mockCorpus 按 (tenant, indexVersion) 隔离生成确定性的本地 mock 语料。
// 不同索引版本 / 租户之间的片段互不可见。
func mockCorpus(tenant, indexVersion string) []Snippet {
	topics := []struct {
		title    string
		content  string
		tags     []string
		category string
	}{
		{"混合检索融合策略", "混合检索同时执行关键词召回 向量召回 与元数据召回 再按可配置权重融合排序", []string{"检索", "融合"}, "engine"},
		{"关键词召回实现", "关键词召回基于词项匹配与词频统计 对查询分词后计算片段得分", []string{"检索", "关键词"}, "engine"},
		{"向量召回实现", "向量召回将查询与片段映射到向量空间 使用余弦相似度计算语义得分", []string{"检索", "向量"}, "engine"},
		{"元数据召回实现", "元数据召回根据标签 分类与标题等结构化字段过滤并打分", []string{"检索", "元数据"}, "engine"},
		{"权重融合与排序", "融合阶段对各路得分归一化后按权重加权求和 重复片段先合并再排序", []string{"融合", "排序"}, "ranking"},
		{"租户与索引隔离", "不同租户与不同索引版本的语料必须隔离 检索结果互不泄露", []string{"租户", "隔离"}, "infra"},
		{"排名历史与回读", "融合参数改变后保留旧排名以便比较 排序页可以回读历史排名", []string{"排名", "历史"}, "ranking"},
		{"分数解释", "每条结果给出关键词 向量 元数据三路得分与融合得分的解释", []string{"解释", "分数"}, "ranking"},
	}

	snippets := make([]Snippet, 0, len(topics)*2)
	for i, t := range topics {
		snippets = append(snippets, Snippet{
			ID:           fmt.Sprintf("%s/%s/doc-%02d", tenant, indexVersion, i),
			Tenant:       tenant,
			IndexVersion: indexVersion,
			Title:        t.title,
			Content:      t.content,
			Tags:         t.tags,
			Category:     t.category,
		})
	}
	// 每个索引版本额外带一条版本专属片段，用于验证版本隔离。
	snippets = append(snippets, Snippet{
		ID:           fmt.Sprintf("%s/%s/doc-version", tenant, indexVersion),
		Tenant:       tenant,
		IndexVersion: indexVersion,
		Title:        fmt.Sprintf("索引版本 %s 说明", indexVersion),
		Content:      fmt.Sprintf("该片段仅存在于索引版本 %s 用于验证索引版本隔离", indexVersion),
		Tags:         []string{"版本", "隔离"},
		Category:     "infra",
	})
	return snippets
}

// pseudoEmbedding 用 FNV 哈希把词项投影到固定维向量，模拟向量嵌入（本地 mock）。
func pseudoEmbedding(tokens []string, dim int) []float64 {
	vec := make([]float64, dim)
	for _, tok := range tokens {
		h := fnv.New64a()
		h.Write([]byte(tok))
		sum := h.Sum64()
		vec[int(sum%uint64(dim))] += 1.0
		vec[int((sum>>16)%uint64(dim))] += 0.5
	}
	return vec
}
