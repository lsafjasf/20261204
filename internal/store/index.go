package store

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/lsafjasf/20261204/indexhealth/internal/model"
)

// LoadManifest reads the live index manifest.
func (s *Store) LoadManifest() (*model.Manifest, error) {
	var man model.Manifest
	if err := ReadJSON(s.ManifestPath(), &man); err != nil {
		return nil, fmt.Errorf("load manifest: %w", err)
	}
	if man.Documents == nil {
		man.Documents = map[string]model.IndexDocument{}
	}
	return &man, nil
}

// SaveManifest atomically persists the manifest.
func (s *Store) SaveManifest(man *model.Manifest) error {
	return WriteJSONAtomic(s.ManifestPath(), man)
}

// LoadActive reads the active pointer. A missing pointer returns nil, nil.
func (s *Store) LoadActive() (*model.ActivePointer, error) {
	var active model.ActivePointer
	if err := ReadJSON(s.ActivePath(), &active); err != nil {
		if IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("load active pointer: %w", err)
	}
	return &active, nil
}

// SaveActive atomically persists the active pointer.
func (s *Store) SaveActive(active *model.ActivePointer) error {
	return WriteJSONAtomic(s.ActivePath(), active)
}

// ListSegmentIDs returns segment ids for every *.seg.json file on disk,
// sorted by id.
func (s *Store) ListSegmentIDs() ([]string, error) {
	entries, err := os.ReadDir(s.SegmentsDir())
	if err != nil {
		if IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read segments dir: %w", err)
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".seg.json") {
			continue
		}
		ids = append(ids, strings.TrimSuffix(entry.Name(), ".seg.json"))
	}
	sort.Strings(ids)
	return ids, nil
}

// LoadSegment reads one fragment file.
func (s *Store) LoadSegment(id string) (*model.SegmentFile, error) {
	var seg model.SegmentFile
	if err := ReadJSON(s.SegmentPath(id), &seg); err != nil {
		return nil, err
	}
	return &seg, nil
}

// SaveSegment atomically writes one fragment file.
func (s *Store) SaveSegment(seg *model.SegmentFile) error {
	return WriteJSONAtomic(s.SegmentPath(seg.ID), seg)
}

// DeleteSegment removes one fragment file.
func (s *Store) DeleteSegment(id string) error {
	if err := os.Remove(s.SegmentPath(id)); err != nil && !IsNotExist(err) {
		return fmt.Errorf("delete segment %s: %w", id, err)
	}
	return nil
}

// ReferencedSegmentIDs returns the union of segment ids referenced by all
// manifest shards, deduplicated and sorted.
func ReferencedSegmentIDs(man *model.Manifest) []string {
	seen := map[string]struct{}{}
	ids := make([]string, 0)
	for _, shard := range man.Shards {
		for _, id := range shard.SegmentIDs {
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

// TopoSegmentIndex builds segment id -> topology segment and shard id map.
func TopoSegmentIndex(topo *model.Topology) (map[string]model.TopoSegment, map[string]string) {
	segs := map[string]model.TopoSegment{}
	shardOf := map[string]string{}
	for _, shard := range topo.Shards {
		for _, seg := range shard.Segments {
			segs[seg.ID] = seg
			shardOf[seg.ID] = shard.ID
		}
	}
	return segs, shardOf
}

// TopoShardIndex builds shard id -> topology shard map.
func TopoShardIndex(topo *model.Topology) map[string]model.TopoShard {
	out := map[string]model.TopoShard{}
	for _, shard := range topo.Shards {
		out[shard.ID] = shard
	}
	return out
}
