// Package pipeline runs the full context-block audit flow for one
// model call and archives every artifact as JSON.
package pipeline

import (
	"fmt"
	"time"

	"contextaudit/internal/archive"
	"contextaudit/internal/diff"
	"contextaudit/internal/domain"
	"contextaudit/internal/mask"
	"contextaudit/internal/mockstore"
	"contextaudit/internal/order"
	"contextaudit/internal/snapshot"
)

// Artifacts lists every file produced by a run.
type Artifacts struct {
	MaskedSources string
	SnapshotDiff  string
	CallResult    string
	SnapshotLog   string
}

// Run executes one full audit pipeline and returns the archived paths.
func Run(store *snapshot.Store, outDir, extractionPath, compressionPath string) (Artifacts, error) {
	extraction, err := mockstore.LoadExtractions(extractionPath)
	if err != nil {
		return Artifacts{}, err
	}
	compression, err := mockstore.LoadCompressions(compressionPath)
	if err != nil {
		return Artifacts{}, err
	}

	blocks := append([]domain.Block(nil), extraction.Blocks...)

	// Snapshot 1: blocks as extracted from the local mock.
	initial := store.Build(blocks, "extraction")
	if err := store.Save(initial); err != nil {
		return Artifacts{}, fmt.Errorf("archive initial snapshot: %w", err)
	}

	// Sensitive source labels are registered before any content changes.
	masked := collectMaskedSources(blocks)
	maskedPath, err := archive.SaveMaskedSources(outDir, extraction.CallID, masked)
	if err != nil {
		return Artifacts{}, err
	}

	// Snapshot 2: after compression/replacement candidates are applied.
	changed, err := applyActions(blocks, compression.Actions)
	if err != nil {
		return Artifacts{}, err
	}
	post := store.Build(changed, "after-compression-or-replacement")
	if err := store.Save(post); err != nil {
		return Artifacts{}, fmt.Errorf("archive post-compression snapshot: %w", err)
	}

	if err := store.VerifyChain(); err != nil {
		return Artifacts{}, fmt.Errorf("snapshot chain verification failed: %w", err)
	}

	// Item-by-item traceability between the two snapshots.
	snapDiff := diff.Snapshots(initial, post)
	diffPath, err := saveDiff(outDir, extraction.CallID, snapDiff)
	if err != nil {
		return Artifacts{}, err
	}

	// The send-order page is provided by the result, not recomputed by
	// consumers.
	result := domain.CallResult{
		CallID:     extraction.CallID,
		CreatedAt:  time.Now().UTC().Format(time.RFC3339Nano),
		SnapshotID: post.ID,
		SendOrder:  order.Page(post),
	}
	resultPath, err := archive.SaveCallResult(outDir, result)
	if err != nil {
		return Artifacts{}, err
	}

	return Artifacts{
		MaskedSources: maskedPath,
		SnapshotDiff:  diffPath,
		CallResult:    resultPath,
		SnapshotLog:   store.Dir() + "/snapshots.jsonl",
	}, nil
}

func collectMaskedSources(blocks []domain.Block) []domain.MaskedSource {
	out := make([]domain.MaskedSource, 0)
	for _, block := range blocks {
		if !block.Sensitive {
			continue
		}
		out = append(out, domain.MaskedSource{
			BlockID:     block.ID,
			SourceKind:  block.Source.Kind,
			MaskedLabel: mask.Label(block.Source, true),
			RefHash:     mask.RefHash(block.Source.Ref),
		})
	}
	return out
}

func applyActions(blocks []domain.Block, actions []domain.CompressionAction) ([]domain.Block, error) {
	byID := make(map[string]int, len(blocks))
	for i, block := range blocks {
		byID[block.ID] = i
	}

	out := append([]domain.Block(nil), blocks...)
	for _, action := range actions {
		index, ok := byID[action.BlockID]
		if !ok {
			return nil, fmt.Errorf("compression targets unknown block %q", action.BlockID)
		}
		if action.Action != "compress" && action.Action != "replace" {
			return nil, fmt.Errorf("block %q uses unsupported action %q", action.BlockID, action.Action)
		}
		out[index].Content = action.NewContent
		out[index].Version++
	}
	return out, nil
}

func saveDiff(dir, callID string, snapDiff domain.SnapshotDiff) (string, error) {
	path := dir + "/snapshot_diff_" + callID + ".json"
	return path, archive.WriteJSONExclusive(path, snapDiff)
}
