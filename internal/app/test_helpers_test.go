package app

import (
	"testing"
	"time"

	"impacttrace/internal/model"
)

func newTestService(t *testing.T, state model.State) (*Service, string) {
	t.Helper()
	dir := t.TempDir()
	svc, err := New(dir, Options{Initial: &state})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return svc, dir
}

func sampleState() model.State {
	now := time.Now().UTC().Truncate(time.Second)
	return model.State{
		Documents: []model.Document{
			{ID: "doc-1", Title: "D1", Status: model.DocumentActive, Version: 1, UpdatedAt: now},
			{ID: "doc-2", Title: "D2", Status: model.DocumentActive, Version: 1, UpdatedAt: now},
		},
		Chunks: []model.Chunk{
			{ID: "chunk-1", DocumentID: "doc-1", Version: 1, Text: "alpha"},
			{ID: "chunk-2", DocumentID: "doc-1", Version: 1, Ordinal: 1, Text: "beta"},
			{ID: "chunk-3", DocumentID: "doc-2", Version: 1, Text: "gamma"},
		},
		Citations: []model.CitationSnapshot{
			{ID: "cite-1", AnswerID: "answer-1", ChunkID: "chunk-1", DocumentID: "doc-1", DocumentVersion: 1, Quote: "alpha", CapturedAt: now},
			{ID: "cite-2", AnswerID: "answer-1", ChunkID: "chunk-2", DocumentID: "doc-1", DocumentVersion: 1, Quote: "beta", CapturedAt: now},
			{ID: "cite-3", AnswerID: "answer-2", ChunkID: "chunk-3", DocumentID: "doc-2", DocumentVersion: 1, Quote: "gamma", CapturedAt: now},
		},
		Answers: []model.Answer{
			{
				ID: "answer-1", Question: "Q1", Conclusion: "A1", Status: model.AnswerPublished, Published: true,
				CreatedAt: now, UpdatedAt: now,
				Claims: []model.Claim{
					{ID: "claim-1", Text: "alpha claim", CitationIDs: []string{"cite-1"}, Status: model.ClaimValid},
					{ID: "claim-2", Text: "beta claim", CitationIDs: []string{"cite-2"}, Status: model.ClaimValid},
				},
			},
			{
				ID: "answer-2", Question: "Q2", Conclusion: "A2", Status: model.AnswerPublished, Published: true,
				CreatedAt: now, UpdatedAt: now,
				Claims: []model.Claim{{ID: "claim-3", Text: "gamma claim", CitationIDs: []string{"cite-3"}, Status: model.ClaimValid}},
			},
		},
		Caches: []model.CacheEntry{
			{ID: "cache-1", Key: "k1", DocumentID: "doc-1", ChunkID: "chunk-1", SourceVersion: 1, Stale: true, CreatedAt: now},
			{ID: "cache-2", Key: "k2", DocumentID: "doc-1", ChunkID: "chunk-2", SourceVersion: 1, Stale: true, CreatedAt: now},
			{ID: "cache-3", Key: "k3", DocumentID: "doc-2", ChunkID: "chunk-3", SourceVersion: 1, Stale: true, CreatedAt: now},
		},
		RunningQueries: []model.RunningQuery{{
			ID: "query-1", Text: "running", CacheKeys: []string{"k1"}, StartedAt: now,
		}},
		CleanupJobs: []model.CleanupJob{},
	}
}
