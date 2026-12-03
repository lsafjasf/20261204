package service

import (
	"docchunker/internal/docchunker"
	"docchunker/internal/store"
)

// Resegment re-runs segmentation but replaces only the blocks overlapping
// [from, to). Human-confirmed boundaries are preserved: any generated block
// that would cross a confirmed offset is split so the pinned edge survives.
func (s *Service) Resegment(from, to int) (*store.ProjectState, error) {
	st, err := s.store.Load()
	if err != nil {
		return nil, err
	}
	doc := docchunker.NewDocument(st.SourceName, st.SourceText)
	if from < 0 || from > to {
		return nil, store.ErrInvalidBoundary
	}
	if to > len(st.SourceText) {
		to = len(st.SourceText)
	}
	if from > len(st.SourceText) {
		return nil, store.ErrInvalidBoundary
	}

	keptBefore, affected, keptAfter := partitionBlocks(st.Blocks, from, to)
	if len(affected) == 0 {
		return st, nil
	}

	regionStart, regionEnd := affected[0].Span.Start.Offset, affected[len(affected)-1].Span.End.Offset
	regionBlocks := docchunker.Segment(doc)
	regionBlocks = filterOverlap(regionBlocks, regionStart, regionEnd)
	regionBlocks = enforceConfirmed(regionBlocks, st.Boundaries, st.SourceText, doc)

	rebuilt := make([]docchunker.Block, 0, len(keptBefore)+len(regionBlocks)+len(keptAfter))
	rebuilt = append(rebuilt, keptBefore...)
	rebuilt = append(rebuilt, regionBlocks...)
	rebuilt = append(rebuilt, keptAfter...)
	docchunker.AssignIDs(rebuilt)
	relink(rebuilt)

	st.Blocks = rebuilt
	st.Report = docchunker.Verify(doc, rebuilt)
	st.Evidence = s.provider.Collect(rebuilt)
	attachEvidence(st.Blocks, st.Evidence)
	return st, s.store.Save(st)
}

// Replay reapplies recorded corrections. With blockID == "" every correction
// is replayed; otherwise only corrections for that block are replayed, which
// is the per-block replay path.
func (s *Service) Replay(blockID string) ([]store.Correction, error) {
	st, err := s.store.Load()
	if err != nil {
		return nil, err
	}
	doc := docchunker.NewDocument(st.SourceName, st.SourceText)
	replayed := []store.Correction{}
	for _, corr := range st.Corrections {
		if blockID != "" && corr.BlockID != blockID {
			continue
		}
		block, err := findBlock(st.Blocks, corr.BlockID)
		if err != nil {
			continue
		}
		start, end := corr.NewBoundary.Start.Offset, corr.NewBoundary.End.Offset
		if end > len(st.SourceText) || start >= end {
			continue
		}
		block.Span = doc.SpanOf(start, end)
		block.Text = st.SourceText[start:end]
		block.Lines = nil
		replayed = append(replayed, corr)
	}
	st.Report = docchunker.Verify(doc, st.Blocks)
	if err := s.store.Save(st); err != nil {
		return nil, err
	}
	return replayed, nil
}

func partitionBlocks(blocks []docchunker.Block, from, to int) (before, affected, after []docchunker.Block) {
	for i := range blocks {
		b := blocks[i]
		switch {
		case b.Span.End.Offset <= from:
			before = append(before, b)
		case b.Span.Start.Offset >= to:
			after = append(after, b)
		default:
			affected = append(affected, b)
		}
	}
	return before, affected, after
}

func filterOverlap(blocks []docchunker.Block, start, end int) []docchunker.Block {
	out := []docchunker.Block{}
	for _, b := range blocks {
		if b.Span.End.Offset > start && b.Span.Start.Offset < end {
			out = append(out, b)
		}
	}
	return out
}

// enforceConfirmed splits any generated block that straddles a pinned
// boundary so the confirmed offset remains a real block edge.
func enforceConfirmed(blocks []docchunker.Block, pinned []store.ConfirmedBoundary,
	text string, doc *docchunker.Document) []docchunker.Block {
	out := make([]docchunker.Block, 0, len(blocks))
	pinnedOffsets := map[int]bool{}
	for _, p := range pinned {
		pinnedOffsets[p.Offset] = true
	}
	for _, b := range blocks {
		cuts := []int{}
		for off := range pinnedOffsets {
			if off > b.Span.Start.Offset && off < b.Span.End.Offset {
				cuts = append(cuts, off)
			}
		}
		if len(cuts) == 0 {
			out = append(out, b)
			continue
		}
		out = append(out, splitAt(b, cuts, text, doc)...)
	}
	return out
}

func splitAt(b docchunker.Block, cuts []int, text string, doc *docchunker.Document) []docchunker.Block {
	sortInts(cuts)
	out := []docchunker.Block{}
	start := b.Span.Start.Offset
	for _, cut := range cuts {
		out = append(out, docchunker.Block{
			Kind: b.Kind, Text: text[start:cut], Span: doc.SpanOf(start, cut),
		})
		start = cut
	}
	out = append(out, docchunker.Block{
		Kind: b.Kind, Text: text[start:b.Span.End.Offset],
		Span: doc.SpanOf(start, b.Span.End.Offset),
	})
	return out
}

func relink(blocks []docchunker.Block) {
	for i := range blocks {
		blocks[i].PrevID = ""
		blocks[i].NextID = ""
		if i > 0 {
			blocks[i].PrevID = blocks[i-1].ID
		}
		if i+1 < len(blocks) {
			blocks[i].NextID = blocks[i+1].ID
		}
	}
}

func sortInts(xs []int) {
	for i := 1; i < len(xs); i++ {
		for j := i; j > 0 && xs[j-1] > xs[j]; j-- {
			xs[j-1], xs[j] = xs[j], xs[j-1]
		}
	}
}
