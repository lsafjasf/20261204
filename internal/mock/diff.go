package mock

import (
	"time"

	"knowledge-freshness/internal/model"
)

// Compare computes the diff between remote documents and the local index.
// This is the locally simulated synchronization diff: added documents are
// missing locally, updated documents have different content hashes and
// deleted documents no longer exist remotely.
func Compare(sourceID string, remote []model.Document, local []*model.Document, at time.Time) model.DiffResult {
	localByID := make(map[string]*model.Document, len(local))
	for _, doc := range local {
		localByID[doc.ID] = doc
	}

	result := model.DiffResult{SourceID: sourceID, At: at}
	seen := make(map[string]bool, len(remote))

	for _, remoteDoc := range remote {
		seen[remoteDoc.ID] = true
		existing, ok := localByID[remoteDoc.ID]
		switch {
		case !ok:
			result.Changes = append(result.Changes, model.DocChange{
				Doc:    remoteDoc,
				Change: model.ChangeAdded,
			})
		case existing.Hash != remoteDoc.Hash:
			result.Changes = append(result.Changes, model.DocChange{
				Doc:     remoteDoc,
				Change:  model.ChangeUpdated,
				OldHash: existing.Hash,
			})
		}
	}

	for _, existing := range local {
		if !seen[existing.ID] {
			result.Changes = append(result.Changes, model.DocChange{
				Doc:    *existing,
				Change: model.ChangeDeleted,
			})
		}
	}
	return result
}

// Suggest builds the locally simulated backfill recommendation for a
// detected change. Recovery only backfills added and changed content;
// deletions are queued for explicit confirmation.
func Suggest(change model.DocChange) model.Suggestion {
	switch change.Change {
	case model.ChangeAdded:
		return model.Suggestion{
			Action: "index_new_document",
			Reason: "remote document is missing from the local index, add it during the next incremental sync",
		}
	case model.ChangeUpdated:
		return model.Suggestion{
			Action: "reindex_changed_document",
			Reason: "content hash differs from the local index, recompute and replace only this document",
		}
	default:
		return model.Suggestion{
			Action: "confirm_deletion",
			Reason: "document disappeared remotely; keep the current index entry until deletion is explicitly confirmed",
		}
	}
}
