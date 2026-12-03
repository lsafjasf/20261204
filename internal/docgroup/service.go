package docgroup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"time"
)

// FileDocumentSource loads retrieval hits from a local mock JSON file.
type FileDocumentSource struct {
	Path string
}

// LoadDocuments implements DocumentSource.
func (f FileDocumentSource) LoadDocuments(_ context.Context) ([]Document, error) {
	return LoadMockDocuments(f.Path)
}

// Service orchestrates grouping, evidence selection, splitting and persistence.
type Service struct {
	source   DocumentSource
	grouper  *Grouper
	evidence EvidenceProvider
	store    *Store
}

// NewService wires the local-mock source, grouper, mock evidence and JSON store.
func NewService(source DocumentSource, evidence EvidenceProvider, store *Store) *Service {
	return &Service{
		source:   source,
		grouper:  NewGrouper(),
		evidence: evidence,
		store:    store,
	}
}

// Search runs the full pipeline: load local-mock hits, refresh index source
// records, group copies/translations/versions, apply recorded splits and pick
// key evidence.
func (s *Service) Search(ctx context.Context) ([]*DocumentGroup, error) {
	docs, err := s.source.LoadDocuments(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.refreshSources(docs); err != nil {
		return nil, err
	}
	groups := s.grouper.Group(docs)
	if err := s.attachEvidence(ctx, groups); err != nil {
		return nil, err
	}

	splits, err := s.store.LoadSplits()
	if err != nil {
		return nil, err
	}
	groups = applySplits(groups, splits.Splits)
	if err := s.attachEvidence(ctx, groups); err != nil {
		return nil, err
	}
	return groups, nil
}

// Groups is an alias for Search, exposed for the result-page interface.
func (s *Service) Groups(ctx context.Context) ([]*DocumentGroup, error) {
	return s.Search(ctx)
}

// Sources returns the persisted index source records, including sources whose
// documents were merged away during deduplication.
func (s *Service) Sources() ([]SourceRecord, error) {
	file, err := s.store.LoadSources()
	if err != nil {
		return nil, err
	}
	return file.Sources, nil
}

// Splits returns the persisted split relationships.
func (s *Service) Splits() ([]SplitRecord, error) {
	file, err := s.store.LoadSplits()
	if err != nil {
		return nil, err
	}
	return file.Splits, nil
}

// Split divides an erroneously merged group into subgroups along the supplied
// member-key partitions. The original group ID and every index source are kept
// so the merge can be restored with Unsplit.
func (s *Service) Split(ctx context.Context, originalGroupID string, partitions [][]string, reason string) (*SplitRecord, error) {
	groups, err := s.Search(ctx)
	if err != nil {
		return nil, err
	}
	var target *DocumentGroup
	for _, group := range groups {
		if group.GroupID == originalGroupID {
			target = group
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("group %q not found", originalGroupID)
	}
	if len(partitions) < 2 {
		return nil, fmt.Errorf("split requires at least two partitions")
	}

	byKey := map[string]GroupMember{}
	for _, member := range target.Members {
		byKey[member.Key] = member
	}
	seen := map[string]bool{}
	resultGroups := make([]string, 0, len(partitions))
	var allKeys []string
	for _, partition := range partitions {
		if len(partition) == 0 {
			return nil, fmt.Errorf("empty partition is not allowed")
		}
		keys := make([]string, 0, len(partition))
		for _, key := range partition {
			if _, ok := byKey[key]; !ok {
				return nil, fmt.Errorf("member %q does not belong to group %q", key, originalGroupID)
			}
			if seen[key] {
				return nil, fmt.Errorf("member %q appears in multiple partitions", key)
			}
			seen[key] = true
			keys = append(keys, key)
			allKeys = append(allKeys, key)
		}
		resultGroups = append(resultGroups, StableGroupID(keys))
	}
	if len(seen) != len(target.Members) {
		return nil, fmt.Errorf("partition must cover all %d members", len(target.Members))
	}

	splitsFile, err := s.store.LoadSplits()
	if err != nil {
		return nil, err
	}
	for _, existing := range splitsFile.Splits {
		if existing.OriginalGroup == originalGroupID && existing.RestoredAt == "" {
			return nil, fmt.Errorf("group %q already has an active split; restore it first", originalGroupID)
		}
	}

	record := SplitRecord{
		SplitID:       "split_" + shortHash(originalGroupID+time.Now().UTC().Format(time.RFC3339Nano)),
		OriginalGroup: originalGroupID,
		ResultGroups:  resultGroups,
		Partitions:    partitions,
		MemberKeys:    allKeys,
		Reason:        reason,
		CreatedAt:     time.Now().UTC().Format(time.RFC3339),
	}
	splitsFile.Splits = append(splitsFile.Splits, record)
	if err := s.store.SaveSplits(splitsFile.Splits); err != nil {
		return nil, err
	}
	return &record, nil
}

// Unsplit restores the original sources of a split group and deactivates the
// split relationship. The argument may be either a split ID or any group ID
// involved in the split. Historical records are retained with a RestoredAt
// timestamp.
func (s *Service) Unsplit(splitOrGroupID string) (*SplitRecord, error) {
	splitsFile, err := s.store.LoadSplits()
	if err != nil {
		return nil, err
	}
	for i := range splitsFile.Splits {
		record := &splitsFile.Splits[i]
		active := record.SplitID == splitOrGroupID ||
			record.OriginalGroup == splitOrGroupID ||
			contains(record.ResultGroups, splitOrGroupID)
		if active && record.RestoredAt == "" {
			record.RestoredAt = time.Now().UTC().Format(time.RFC3339)
			if err := s.store.SaveSplits(splitsFile.Splits); err != nil {
				return nil, err
			}
			return record, nil
		}
	}
	return nil, fmt.Errorf("no active split found for %q", splitOrGroupID)
}

func (s *Service) refreshSources(docs []Document) error {
	records := make([]SourceRecord, 0, len(docs))
	for _, doc := range docs {
		records = append(records, SourceRecord{
			MemberKey:   doc.MemberKey(),
			DocID:       doc.DocID,
			IndexSource: doc.IndexSource,
			Lang:        doc.Lang,
			Version:     doc.Version,
			Title:       doc.Title,
			Location:    doc.Location,
		})
	}
	return s.store.SaveSources(records)
}

func (s *Service) attachEvidence(ctx context.Context, groups []*DocumentGroup) error {
	if s.evidence == nil {
		return nil
	}
	for _, group := range groups {
		evidence, err := s.evidence.EvidenceFor(ctx, group)
		if err != nil {
			return err
		}
		group.KeyEvidence = evidence
	}
	return nil
}

// applySplits rebuilds groups according to active split records. Each split
// subgroup gets a recomputed stable ID and its own evidence; version
// differences remain visible.
func applySplits(groups []*DocumentGroup, splits []SplitRecord) []*DocumentGroup {
	active := map[string]SplitRecord{}
	for _, split := range splits {
		if split.RestoredAt == "" {
			active[split.OriginalGroup] = split
		}
	}
	if len(active) == 0 {
		return groups
	}

	out := make([]*DocumentGroup, 0, len(groups))
	for _, group := range groups {
		split, ok := active[group.GroupID]
		if !ok {
			out = append(out, group)
			continue
		}
		partitionByID := map[string][]GroupMember{}
		for idx, keys := range split.Partitions {
			for _, key := range keys {
				for _, member := range group.Members {
					if member.Key == key {
						partitionByID[split.ResultGroups[idx]] = append(partitionByID[split.ResultGroups[idx]], member)
					}
				}
			}
		}
		subIDs := append([]string(nil), split.ResultGroups...)
		sort.Strings(subIDs)
		for _, subID := range subIDs {
			out = append(out, rebuildSubgroup(subID, group, partitionByID[subID]))
		}
	}
	return out
}

func rebuildSubgroup(subID string, parent *DocumentGroup, members []GroupMember) *DocumentGroup {
	sort.Slice(members, func(i, j int) bool { return members[i].Key < members[j].Key })
	titleSet, langSet, sourceSet, versionSet := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	keys := make([]string, 0, len(members))
	for _, member := range members {
		keys = append(keys, member.Key)
		titleSet[member.Title] = true
		langSet[member.Lang] = true
		sourceSet[member.IndexSource] = true
		if member.Version != "" {
			versionSet[member.Version] = true
		}
	}
	title := parent.Title
	if len(members) > 0 {
		title = members[0].Title
	}
	return &DocumentGroup{
		GroupID:        subID,
		LineageID:      parent.LineageID,
		Title:          title,
		Titles:         sortedKeys(titleSet),
		Languages:      sortedKeys(langSet),
		IndexSources:   sortedKeys(sourceSet),
		Members:        members,
		MemberCount:    len(members),
		HasVersionDiff: len(versionSet) > 1,
		Versions:       versionsForMembers(members),
	}
}

func versionsForMembers(members []GroupMember) []VersionInfo {
	type bucket struct {
		langs, sources map[string]bool
		keys           []string
	}
	buckets := map[string]*bucket{}
	var order []string
	for _, member := range members {
		b, ok := buckets[member.Version]
		if !ok {
			b = &bucket{langs: map[string]bool{}, sources: map[string]bool{}}
			buckets[member.Version] = b
			order = append(order, member.Version)
		}
		b.langs[member.Lang] = true
		b.sources[member.IndexSource] = true
		b.keys = append(b.keys, member.Key)
	}
	sort.Slice(order, func(i, j int) bool { return compareVersions(order[i], order[j]) > 0 })
	out := make([]VersionInfo, 0, len(order))
	for _, version := range order {
		b := buckets[version]
		sort.Strings(b.keys)
		out = append(out, VersionInfo{
			Version:      version,
			Languages:    sortedKeys(b.langs),
			IndexSources: sortedKeys(b.sources),
			MemberKeys:   b.keys,
		})
	}
	return out
}

func contains(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func shortHash(input string) string {
	sum := sha256.Sum256([]byte(input))
	return hex.EncodeToString(sum[:])[:12]
}
