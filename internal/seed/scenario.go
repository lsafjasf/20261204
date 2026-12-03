// Package seed builds a deterministic local fixture workspace that contains
// one planted discrepancy of every checked category, so the health check,
// plan, item repair and switch gate can be exercised end to end.
package seed

import (
	"github.com/lsafjasf/20261204/indexhealth/internal/contenthash"
	"github.com/lsafjasf/20261204/indexhealth/internal/model"
)

// StaleDoc003Content is the old content still indexed for doc-003.
const StaleDoc003Content = "SHA-256 用于校验文档内容。"

// Documents returns the source-of-truth corpus (8 documents).
func Documents() []model.Document {
	return []model.Document{
		{
			ID: "doc-001", Title: "搜索索引概览", UpdatedAt: "2026-11-20T09:00:00Z",
			Content: "索引健康检查核对文档数、分片数、内容哈希、权限标签和孤儿片段。",
			Labels:  []string{"public", "team:search"},
		},
		{
			ID: "doc-002", Title: "分片与片段", UpdatedAt: "2026-11-21T09:00:00Z",
			Content: "分片是索引的水平分区，片段是分片内不可变的段文件。",
			Labels:  []string{"public", "team:search", "team:infra"},
		},
		{
			ID: "doc-003", Title: "内容哈希校验", UpdatedAt: "2026-12-01T09:00:00Z",
			Content: "SHA-256 用于校验文档内容是否一致，哈希不匹配说明索引内容已经过期。",
			Labels:  []string{"public", "team:search"},
		},
		{
			ID: "doc-004", Title: "权限标签", UpdatedAt: "2026-11-22T09:00:00Z",
			Content: "权限标签决定文档对哪些团队可见，例如 team:search 与 team:sec。",
			Labels:  []string{"team:search", "team:sec"},
		},
		{
			ID: "doc-005", Title: "孤儿片段", UpdatedAt: "2026-11-23T09:00:00Z",
			Content: "未被任何分片引用的片段文件称为孤儿片段，健康检查发现后应清理。",
			Labels:  []string{"public"},
		},
		{
			ID: "doc-006", Title: "重建计划", UpdatedAt: "2026-11-24T09:00:00Z",
			Content: "发现差异后应生成有序的重建计划，按差异逐项修复并重新复核。",
			Labels:  []string{"team:infra"},
		},
		{
			ID: "doc-007", Title: "原子切换", UpdatedAt: "2026-11-25T09:00:00Z",
			Content: "切换活动索引之前，必须对比文档数、片段数和内容哈希，全部一致才切换。",
			Labels:  []string{"public", "team:search"},
		},
		{
			ID: "doc-008", Title: "健康页", UpdatedAt: "2026-11-26T09:00:00Z",
			Content: "健康页由本地 HTTP 服务列出检查结果、差异清单与重建计划。",
			Labels:  []string{"public", "team:search"},
		},
	}
}

// Topology returns the desired 3-shard / 4-segment layout.
func Topology() *model.Topology {
	return &model.Topology{
		IndexID:      "idx-desired",
		ShardCount:   3,
		SegmentCount: 4,
		Shards: []model.TopoShard{
			{ID: "shard-0", Segments: []model.TopoSegment{
				{ID: "seg-001", DocIDs: []string{"doc-001", "doc-002"}},
				{ID: "seg-002", DocIDs: []string{"doc-003"}},
			}},
			{ID: "shard-1", Segments: []model.TopoSegment{
				{ID: "seg-003", DocIDs: []string{"doc-004", "doc-005", "doc-006"}},
			}},
			{ID: "shard-2", Segments: []model.TopoSegment{
				{ID: "seg-004", DocIDs: []string{"doc-007", "doc-008"}},
			}},
		},
	}
}

// CorpusHash returns the authoritative SHA-256 hash of a corpus document.
func CorpusHash(doc model.Document) string { return contenthash.String(doc.Content) }

// CorpusByID builds an id -> document map.
func CorpusByID(docs []model.Document) map[string]model.Document {
	out := make(map[string]model.Document, len(docs))
	for _, doc := range docs {
		out[doc.ID] = doc
	}
	return out
}
