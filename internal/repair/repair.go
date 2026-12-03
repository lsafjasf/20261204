// Package repair applies item-by-item fixes for ledger differences against
// the local index workspace. Every action mutates JSON files through the
// standard library and is idempotent.
package repair

import (
	"context"
	"fmt"
	"strings"

	"github.com/lsafjasf/20261204/indexhealth/internal/contenthash"
	"github.com/lsafjasf/20261204/indexhealth/internal/model"
	"github.com/lsafjasf/20261204/indexhealth/internal/store"
)

// Executor performs repair actions.
type Executor struct {
	Store *store.Store
}

// New creates an Executor.
func New(st *store.Store) *Executor { return &Executor{Store: st} }

// Fix applies the action for one diff and returns a human-readable note.
func (e *Executor) Fix(_ context.Context, d model.Diff) (string, error) {
	switch d.Kind {
	case model.KindDocCount:
		return e.fixDocCount()
	case model.KindShardCount:
		return e.fixShardCount()
	case model.KindContentHash:
		return e.fixContentHash(d.Scope)
	case model.KindPermissionLabel:
		return e.fixPermissionLabels(d.Scope)
	case model.KindOrphanSegment:
		return e.fixOrphanSegment(d.Scope)
	case model.KindMissingSegment:
		return e.fixMissingSegment(d.Scope)
	case model.KindSegmentMembership:
		return e.fixSegmentMembership(d.Scope)
	default:
		return "", fmt.Errorf("no repair action for kind %q", d.Kind)
	}
}

func scopeID(scope, prefix string) string {
	return strings.TrimPrefix(scope, prefix)
}

// placement finds the topology shard/segment that should contain docID.
func placement(topo *model.Topology, docID string) (shardID, segmentID string, ok bool) {
	for _, shard := range topo.Shards {
		for _, seg := range shard.Segments {
			for _, id := range seg.DocIDs {
				if id == docID {
					return shard.ID, seg.ID, true
				}
			}
		}
	}
	return "", "", false
}

// ensureShardSegment makes sure manifest references shardID/segmentID.
func ensureShardSegment(man *model.Manifest, shardID, segmentID string) {
	for i := range man.Shards {
		if man.Shards[i].ID == shardID {
			for _, id := range man.Shards[i].SegmentIDs {
				if id == segmentID {
					return
				}
			}
			man.Shards[i].SegmentIDs = append(man.Shards[i].SegmentIDs, segmentID)
			return
		}
	}
	man.Shards = append(man.Shards, model.Shard{ID: shardID, SegmentIDs: []string{segmentID}})
}

// rebuildSegmentFile rewrites one fragment from topology membership and the
// current manifest hashes.
func (e *Executor) rebuildSegmentFile(segID string, topo *model.Topology, man *model.Manifest) (*model.SegmentFile, error) {
	var topoSeg *model.TopoSegment
	shardID := ""
	for _, shard := range topo.Shards {
		for _, seg := range shard.Segments {
			if seg.ID == segID {
				topoSeg = &seg
				shardID = shard.ID
			}
		}
	}
	if topoSeg == nil {
		return nil, fmt.Errorf("topology has no segment %s", segID)
	}
	seg := &model.SegmentFile{ID: segID, Shard: shardID, DocIDs: append([]string(nil), topoSeg.DocIDs...)}
	seg.Checksum = contenthash.SegmentChecksum(seg.DocIDs, man.Documents)
	if err := e.Store.SaveSegment(seg); err != nil {
		return nil, err
	}
	return seg, nil
}

func (e *Executor) fixDocCount() (string, error) {
	docs, topo, man, err := e.loadAll()
	if err != nil {
		return "", err
	}
	byID := map[string]model.Document{}
	for _, doc := range docs {
		byID[doc.ID] = doc
	}
	added := []string{}
	touchedSegs := map[string]struct{}{}
	for _, doc := range docs {
		if _, exists := man.Documents[doc.ID]; exists {
			continue
		}
		shardID, segID, ok := placement(topo, doc.ID)
		if !ok {
			return "", fmt.Errorf("doc %s has no placement in topology", doc.ID)
		}
		ensureShardSegment(man, shardID, segID)
		man.Documents[doc.ID] = model.IndexDocument{
			Shard: shardID, Segment: segID,
			Hash:   contenthash.String(doc.Content),
			Labels: append([]string(nil), doc.Labels...),
		}
		added = append(added, doc.ID)
		touchedSegs[segID] = struct{}{}
	}
	man.DocCount = len(man.Documents)
	man.ShardCount = len(man.Shards)
	man.SegmentCount = len(store.ReferencedSegmentIDs(man))
	if err := e.Store.SaveManifest(man); err != nil {
		return "", err
	}
	for segID := range touchedSegs {
		if _, err := e.rebuildSegmentFile(segID, topo, man); err != nil {
			return "", err
		}
	}
	if len(added) == 0 {
		return "文档数已与语料一致，无需补齐", nil
	}
	return fmt.Sprintf("已补齐 %d 篇缺失文档: %s", len(added), strings.Join(added, ", ")), nil
}

func (e *Executor) fixShardCount() (string, error) {
	_, topo, man, err := e.loadAll()
	if err != nil {
		return "", err
	}
	topoIDs := map[string]struct{}{}
	for _, shard := range topo.Shards {
		topoIDs[shard.ID] = struct{}{}
	}
	kept := man.Shards[:0]
	removed := []string{}
	for _, shard := range man.Shards {
		if _, ok := topoIDs[shard.ID]; ok {
			kept = append(kept, shard)
		} else {
			removed = append(removed, shard.ID)
		}
	}
	man.Shards = kept
	for _, shard := range topo.Shards {
		found := false
		for _, existing := range man.Shards {
			if existing.ID == shard.ID {
				found = true
				break
			}
		}
		if !found {
			segIDs := make([]string, 0, len(shard.Segments))
			for _, seg := range shard.Segments {
				segIDs = append(segIDs, seg.ID)
			}
			man.Shards = append(man.Shards, model.Shard{ID: shard.ID, SegmentIDs: segIDs})
		}
	}
	man.ShardCount = len(man.Shards)
	man.SegmentCount = len(store.ReferencedSegmentIDs(man))
	if err := e.Store.SaveManifest(man); err != nil {
		return "", err
	}
	if len(removed) == 0 {
		return "分片拓扑已与 topology 一致", nil
	}
	return fmt.Sprintf("已移除 %d 个多余分片: %s", len(removed), strings.Join(removed, ", ")), nil
}

func (e *Executor) fixContentHash(scope string) (string, error) {
	docID := scopeID(scope, "doc:")
	docs, topo, man, err := e.loadAll()
	if err != nil {
		return "", err
	}
	var doc *model.Document
	for i := range docs {
		if docs[i].ID == docID {
			doc = &docs[i]
			break
		}
	}
	if doc == nil {
		return "", fmt.Errorf("corpus document %s not found", docID)
	}
	idx, ok := man.Documents[docID]
	if !ok {
		return "", fmt.Errorf("index document %s not found; run doc_count repair first", docID)
	}
	oldHash := idx.Hash
	newHash := contenthash.String(doc.Content)
	idx.Hash = newHash
	man.Documents[docID] = idx
	if err := e.Store.SaveManifest(man); err != nil {
		return "", err
	}
	if _, err := e.rebuildSegmentFile(idx.Segment, topo, man); err != nil {
		return "", err
	}
	return fmt.Sprintf("已按语料正文重算 %s 哈希（%s… -> %s…）", docID, contenthash.Short(oldHash), contenthash.Short(newHash)), nil
}

func (e *Executor) fixPermissionLabels(scope string) (string, error) {
	docID := scopeID(scope, "doc:")
	docs, _, man, err := e.loadAll()
	if err != nil {
		return "", err
	}
	var doc *model.Document
	for i := range docs {
		if docs[i].ID == docID {
			doc = &docs[i]
			break
		}
	}
	if doc == nil {
		return "", fmt.Errorf("corpus document %s not found", docID)
	}
	idx, ok := man.Documents[docID]
	if !ok {
		return "", fmt.Errorf("index document %s not found", docID)
	}
	idx.Labels = append([]string(nil), doc.Labels...)
	man.Documents[docID] = idx
	if err := e.Store.SaveManifest(man); err != nil {
		return "", err
	}
	return fmt.Sprintf("已将 %s 权限标签同步为 [%s]", docID, strings.Join(doc.Labels, ", ")), nil
}

func (e *Executor) fixOrphanSegment(scope string) (string, error) {
	segID := scopeID(scope, "segment:")
	if err := e.Store.DeleteSegment(segID); err != nil {
		return "", err
	}
	return fmt.Sprintf("已删除孤儿片段文件 index/segments/%s.seg.json", segID), nil
}

func (e *Executor) fixMissingSegment(scope string) (string, error) {
	segID := scopeID(scope, "segment:")
	_, topo, man, err := e.loadAll()
	if err != nil {
		return "", err
	}
	seg, err := e.rebuildSegmentFile(segID, topo, man)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("已依据拓扑重建片段 %s（%d 篇文档，checksum %s…）", segID, len(seg.DocIDs), contenthash.Short(seg.Checksum)), nil
}

func (e *Executor) fixSegmentMembership(scope string) (string, error) {
	segID := scopeID(scope, "segment:")
	docs, topo, man, err := e.loadAll()
	if err != nil {
		return "", err
	}
	byID := map[string]model.Document{}
	for _, doc := range docs {
		byID[doc.ID] = doc
	}
	var topoSeg *model.TopoSegment
	var shardID string
	for _, shard := range topo.Shards {
		for i := range shard.Segments {
			if shard.Segments[i].ID == segID {
				topoSeg = &shard.Segments[i]
				shardID = shard.ID
			}
		}
	}
	if topoSeg == nil {
		return "", fmt.Errorf("topology has no segment %s", segID)
	}
	for _, docID := range topoSeg.DocIDs {
		doc, ok := byID[docID]
		if !ok {
			return "", fmt.Errorf("topology references unknown corpus doc %s", docID)
		}
		if _, exists := man.Documents[docID]; !exists {
			man.Documents[docID] = model.IndexDocument{
				Shard: shardID, Segment: segID,
				Hash:   contenthash.String(doc.Content),
				Labels: append([]string(nil), doc.Labels...),
			}
		}
	}
	ensureShardSegment(man, shardID, segID)
	man.DocCount = len(man.Documents)
	man.ShardCount = len(man.Shards)
	man.SegmentCount = len(store.ReferencedSegmentIDs(man))
	if err := e.Store.SaveManifest(man); err != nil {
		return "", err
	}
	seg, err := e.rebuildSegmentFile(segID, topo, man)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("已按拓扑重写片段 %s 成员 [%s]", segID, strings.Join(seg.DocIDs, ", ")), nil
}

func (e *Executor) loadAll() ([]model.Document, *model.Topology, *model.Manifest, error) {
	docs, err := e.Store.LoadDocuments()
	if err != nil {
		return nil, nil, nil, err
	}
	topo, err := e.Store.LoadTopology()
	if err != nil {
		return nil, nil, nil, err
	}
	man, err := e.Store.LoadManifest()
	if err != nil {
		return nil, nil, nil, err
	}
	return docs, topo, man, nil
}
