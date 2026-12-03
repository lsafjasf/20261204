// Package service orchestrates segmentation, verification, evidence,
// boundary corrections and block-scoped replay on top of the JSON store.
package service

import (
	"fmt"
	"time"

	"docchunker/internal/docchunker"
	"docchunker/internal/evidence"
	"docchunker/internal/store"
)

type Service struct {
	store    *store.Store
	provider evidence.Provider
}

func New(st *store.Store, p evidence.Provider) *Service {
	return &Service{store: st, provider: p}
}

func nowUTC() string { return time.Now().UTC().Format(time.RFC3339) }

// Initialize segments a new source document, verifies it, collects mock
// cross-block evidence and persists everything to JSON.
func (s *Service) Initialize(name, text string) (*store.ProjectState, error) {
	doc := docchunker.NewDocument(name, text)
	blocks := docchunker.Segment(doc)
	report := docchunker.Verify(doc, blocks)
	ev := s.provider.Collect(blocks)
	attachEvidence(blocks, ev)
	st := &store.ProjectState{
		SourceName: name,
		SourceText: text,
		Blocks:     blocks,
		Evidence:   ev,
		Report:     report,
	}
	return st, s.store.Save(st)
}

func attachEvidence(blocks []docchunker.Block, ev []evidence.CrossBlockEvidence) {
	index := map[string]*docchunker.Block{}
	for i := range blocks {
		index[blocks[i].ID] = &blocks[i]
		blocks[i].Evidence = nil
	}
	for _, e := range ev {
		if b, ok := index[e.LeftID]; ok {
			b.Evidence = append(b.Evidence, e.ID)
		}
		if b, ok := index[e.RightID]; ok {
			b.Evidence = append(b.Evidence, e.ID)
		}
	}
}

// Confirm marks a boundary edge as human-confirmed. Confirmed edges are
// pinned and later re-segmentation is blocked from overwriting them.
func (s *Service) Confirm(blockID, edge string) (*store.ConfirmedBoundary, error) {
	st, err := s.store.Load()
	if err != nil {
		return nil, err
	}
	block, err := findBlock(st.Blocks, blockID)
	if err != nil {
		return nil, err
	}
	pt := block.Span.Start
	if edge == "end" {
		pt = block.Span.End
	}
	for i := range st.Boundaries {
		if st.Boundaries[i].Offset == pt.Offset && st.Boundaries[i].Edge == edge {
			return &st.Boundaries[i], nil
		}
	}
	cb := store.ConfirmedBoundary{
		Offset: pt.Offset, Line: pt.Line, Column: pt.Column,
		BlockID: blockID, Edge: edge, Kind: block.Kind, ConfirmedAt: nowUTC(),
	}
	st.Boundaries = append(st.Boundaries, cb)
	if err := s.store.Save(st); err != nil {
		return nil, err
	}
	return &cb, nil
}

// Correct moves a block boundary while retaining the original coordinates
// in the correction record. A confirmed edge cannot be moved.
func (s *Service) Correct(blockID string, newStart, newEnd int, reason string) (*store.Correction, error) {
	st, err := s.store.Load()
	if err != nil {
		return nil, err
	}
	doc := docchunker.NewDocument(st.SourceName, st.SourceText)
	if newStart < 0 || newEnd > len(st.SourceText) || newStart >= newEnd {
		return nil, store.ErrInvalidBoundary
	}
	block, err := findBlock(st.Blocks, blockID)
	if err != nil {
		return nil, err
	}
	if s.touchesConfirmed(st.Boundaries, block.Span) {
		return nil, fmt.Errorf("%w: block %s", store.ErrConfirmed, blockID)
	}
	corr := store.Correction{
		ID:          fmt.Sprintf("C%04d", len(st.Corrections)+1),
		BlockID:     blockID,
		OldBoundary: block.Span,
		NewBoundary: doc.SpanOf(newStart, newEnd),
		Reason:      reason,
		AppliedAt:   nowUTC(),
	}
	block.Text = st.SourceText[newStart:newEnd]
	block.Span = corr.NewBoundary
	block.Lines = nil
	st.Corrections = append(st.Corrections, corr)
	st.Report = docchunker.Verify(doc, st.Blocks)
	if err := s.store.Save(st); err != nil {
		return nil, err
	}
	return &corr, nil
}

func (s *Service) touchesConfirmed(bs []store.ConfirmedBoundary, span docchunker.Span) bool {
	for _, b := range bs {
		if b.Offset == span.Start.Offset || b.Offset == span.End.Offset {
			return true
		}
	}
	return false
}

func findBlock(blocks []docchunker.Block, id string) (*docchunker.Block, error) {
	for i := range blocks {
		if blocks[i].ID == id {
			return &blocks[i], nil
		}
	}
	return nil, fmt.Errorf("%w: %s", store.ErrNotFound, id)
}
