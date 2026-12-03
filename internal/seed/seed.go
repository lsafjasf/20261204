package seed

import (
	"time"

	"github.com/lsafjasf/20261204/indexhealth/internal/contenthash"
	"github.com/lsafjasf/20261204/indexhealth/internal/model"
	"github.com/lsafjasf/20261204/indexhealth/internal/store"
)

// Write materializes the seeded scenario under root. It is deterministic
// apart from timestamps and is safe to re-run (it restores the defective
// starting state).
func Write(root string) error {
	st := store.New(root)
	if err := st.EnsureDirs(); err != nil {
		return err
	}

	docs := Documents()
	byID := CorpusByID(docs)
	topo := Topology()

	for _, doc := range docs {
		if err := st.SaveDocument(doc); err != nil {
			return err
		}
	}
	if err := st.SaveTopology(topo); err != nil {
		return err
	}

	staleHashDoc003 := contenthash.String(StaleDoc003Content)
	man := &model.Manifest{
		IndexID:      "idx-live-20261203",
		Generation:   1,
		DocCount:     7,
		ShardCount:   4,
		SegmentCount: 4,
		Shards: []model.Shard{
			{ID: "shard-0", SegmentIDs: []string{"seg-001", "seg-002"}},
			{ID: "shard-1", SegmentIDs: []string{"seg-003"}},
			{ID: "shard-2", SegmentIDs: []string{"seg-004"}},
			{ID: "shard-9", SegmentIDs: nil}, // 多余的空分片
		},
		Documents: map[string]model.IndexDocument{
			"doc-001": {Shard: "shard-0", Segment: "seg-001", Hash: CorpusHash(byID["doc-001"]), Labels: append([]string(nil), byID["doc-001"].Labels...)},
			// doc-002 缺少权限标签 team:infra
			"doc-002": {Shard: "shard-0", Segment: "seg-001", Hash: CorpusHash(byID["doc-002"]), Labels: []string{"public", "team:search"}},
			// doc-003 内容已更新，索引仍是旧哈希
			"doc-003": {Shard: "shard-0", Segment: "seg-002", Hash: staleHashDoc003, Labels: append([]string(nil), byID["doc-003"].Labels...)},
			"doc-004": {Shard: "shard-1", Segment: "seg-003", Hash: CorpusHash(byID["doc-004"]), Labels: append([]string(nil), byID["doc-004"].Labels...)},
			"doc-005": {Shard: "shard-1", Segment: "seg-003", Hash: CorpusHash(byID["doc-005"]), Labels: append([]string(nil), byID["doc-005"].Labels...)},
			"doc-006": {Shard: "shard-1", Segment: "seg-003", Hash: CorpusHash(byID["doc-006"]), Labels: append([]string(nil), byID["doc-006"].Labels...)},
			// doc-007 带有已失效的多余标签 legacy，且 seg-004 成员缺少 doc-008
			"doc-007": {Shard: "shard-2", Segment: "seg-004", Hash: CorpusHash(byID["doc-007"]), Labels: []string{"public", "team:search", "legacy"}},
			// doc-008 完全未入索引 -> 文档数 8 vs 7
		},
	}
	if err := st.SaveManifest(man); err != nil {
		return err
	}

	// Fragment files. seg-003 is deliberately absent (referenced but missing).
	segments := []model.SegmentFile{
		{ID: "seg-001", Shard: "shard-0", DocIDs: []string{"doc-001", "doc-002"}},
		{ID: "seg-002", Shard: "shard-0", DocIDs: []string{"doc-003"}},
		{ID: "seg-004", Shard: "shard-2", DocIDs: []string{"doc-007"}},
		// 孤儿片段：磁盘存在但没有任何分片引用
		{ID: "seg-orphan-01", Shard: "shard-legacy", DocIDs: []string{"doc-orphan-001"}},
	}
	for i := range segments {
		seg := segments[i]
		seg.Checksum = contenthash.SegmentChecksum(seg.DocIDs, man.Documents)
		if err := st.SaveSegment(&seg); err != nil {
			return err
		}
	}

	if err := writeMockFixture(st.MockFixturePath(), docs, staleHashDoc003); err != nil {
		return err
	}

	active := &model.ActivePointer{
		ActiveIndex: "index/manifest.json",
		IndexID:     man.IndexID,
		Generation:  man.Generation,
		Validated:   false,
		UpdatedAt:   time.Now().UTC(),
	}
	return st.SaveActive(active)
}

func writeMockFixture(path string, docs []model.Document, staleDoc003Hash string) error {
	results := make([]model.MockComparison, 0, len(docs))
	for _, doc := range docs {
		expected := CorpusHash(doc)
		res := model.MockComparison{
			DocID:        doc.ID,
			Verdict:      "equal",
			ExpectedHash: expected,
			ObservedHash: expected,
			Source:       "local-mock-fixture",
			Note:         "本地 mock 比对：内容哈希一致",
		}
		if doc.ID == "doc-003" {
			res.Verdict = "modified"
			res.ObservedHash = staleDoc003Hash
			res.Note = "本地 mock 比对：语料内容已更新，在线索引仍为旧内容哈希"
		}
		results = append(results, res)
	}
	return store.WriteJSONAtomic(path, map[string]any{
		"service": "local-content-mock",
		"note":    "内容比对结果由本地 mock 夹具承载，HTTP 服务 /v1/content/compare 返回以下结果",
		"results": results,
	})
}
