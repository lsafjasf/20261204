// Package diff computes item-by-item, field-level differences between
// two immutable snapshots.
package diff

import (
	"contextaudit/internal/domain"
)

// Snapshots compares two snapshots and returns one BlockChange per block
// that is added, removed, or field-changed. Unchanged blocks are listed
// too so every item can be traced back.
func Snapshots(from, to domain.Snapshot) domain.SnapshotDiff {
	fromMap := indexRecords(from.Records)
	toMap := indexRecords(to.Records)

	changes := make([]domain.BlockChange, 0)

	for _, old := range from.Records {
		next, ok := toMap[old.BlockID]
		if !ok {
			changes = append(changes, domain.BlockChange{BlockID: old.BlockID, Status: "removed"})
			continue
		}
		changes = append(changes, compareRecord(old, next))
	}
	for _, next := range to.Records {
		if _, ok := fromMap[next.BlockID]; !ok {
			changes = append(changes, domain.BlockChange{
				BlockID: next.BlockID,
				Status:  "added",
				Changes: []domain.FieldChange{
					{Field: "record", Before: nil, After: next},
				},
			})
		}
	}

	return domain.SnapshotDiff{
		FromSnapshot: from.ID,
		ToSnapshot:   to.ID,
		Changes:      changes,
	}
}

func indexRecords(records []domain.BlockRecord) map[string]domain.BlockRecord {
	m := make(map[string]domain.BlockRecord, len(records))
	for _, record := range records {
		m[record.BlockID] = record
	}
	return m
}

func compareRecord(old, next domain.BlockRecord) domain.BlockChange {
	change := domain.BlockChange{BlockID: old.BlockID, Status: "unchanged"}
	add := func(field string, before, after interface{}) {
		change.Changes = append(change.Changes, domain.FieldChange{
			Field: field, Before: before, After: after,
		})
	}

	if old.Priority != next.Priority {
		add("priority", old.Priority, next.Priority)
	}
	if old.Tokens != next.Tokens {
		add("tokens", old.Tokens, next.Tokens)
	}
	if old.Version != next.Version {
		add("version", old.Version, next.Version)
	}
	if old.SourceLabel != next.SourceLabel {
		add("source_label", old.SourceLabel, next.SourceLabel)
	}
	if old.ContentHash != next.ContentHash {
		add("content_hash", old.ContentHash, next.ContentHash)
	}
	if old.Sequence != next.Sequence {
		add("sequence", old.Sequence, next.Sequence)
	}
	if len(change.Changes) > 0 {
		change.Status = "changed"
	}
	return change
}
