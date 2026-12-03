// Package order determines the final send order from a snapshot.
package order

import (
	"sort"

	"contextaudit/internal/domain"
)

// Page builds the send-order page that is embedded in the call result.
// Higher priority is sent first; ties keep the snapshot's original
// sequence so ordering stays deterministic and auditable.
func Page(snap domain.Snapshot) domain.SendOrderPage {
	records := make([]domain.BlockRecord, len(snap.Records))
	copy(records, snap.Records)

	sort.SliceStable(records, func(i, j int) bool {
		if records[i].Priority != records[j].Priority {
			return records[i].Priority > records[j].Priority
		}
		return records[i].Sequence < records[j].Sequence
	})

	ordered := make([]domain.OrderedBlock, 0, len(records))
	for position, record := range records {
		ordered = append(ordered, domain.OrderedBlock{
			Order:       position + 1,
			BlockID:     record.BlockID,
			SourceLabel: record.SourceLabel,
			Priority:    record.Priority,
			Tokens:      record.Tokens,
			Version:     record.Version,
		})
	}

	return domain.SendOrderPage{
		SnapshotID:  snap.ID,
		Ordered:     ordered,
		TotalTokens: snap.TotalTokens,
	}
}
