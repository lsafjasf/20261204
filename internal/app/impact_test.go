package app

import (
	"testing"

	"impacttrace/internal/model"
)

func TestDeleteDocumentTracesChunksCitationsAndAnswers(t *testing.T) {
	svc, dir := newTestService(t, sampleState())

	report, err := svc.DeleteDocument("doc-1")
	if err != nil {
		t.Fatalf("DeleteDocument: %v", err)
	}
	if report.Operation != "delete" || report.DocumentID != "doc-1" {
		t.Fatalf("unexpected report: %+v", report)
	}
	if len(report.ChunkIDs) != 2 || len(report.CitationIDs) != 2 {
		t.Fatalf("trace did not include all chunks/citations: %+v", report)
	}
	if len(report.AnswerIDs) != 1 || report.AnswerIDs[0] != "answer-1" {
		t.Fatalf("unexpected affected answers: %+v", report.AnswerIDs)
	}
	if len(report.ClaimVerdicts) != 2 {
		t.Fatalf("expected two local mock verdicts, got %+v", report.ClaimVerdicts)
	}
	for _, verdict := range report.ClaimVerdicts {
		if verdict.Status != model.ClaimSourceInvalid {
			t.Fatalf("expected invalid verdict: %+v", verdict)
		}
	}

	answer, err := svc.Answer("answer-1")
	if err != nil {
		t.Fatalf("Answer: %v", err)
	}
	if !answer.Published || answer.Status != model.AnswerPublished {
		t.Fatalf("published answer must be retained: %+v", answer)
	}
	if !answer.SourceInvalid || answer.RegeneratePath == "" {
		t.Fatalf("answer must be marked invalid with regenerate path: %+v", answer)
	}
	if answer.Claims[0].Status != model.ClaimSourceInvalid {
		t.Fatalf("affected claim was not marked: %+v", answer.Claims[0])
	}

	state := svc.Snapshot()
	if state.Answers[1].SourceInvalid {
		t.Fatal("unrelated answer should not be invalidated")
	}
	for _, citation := range state.Citations[:2] {
		if !citation.Invalid {
			t.Fatalf("citation should be invalid: %+v", citation)
		}
	}

	reopened, err := New(dir, Options{})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	reopenedAnswer, err := reopened.Answer("answer-1")
	if err != nil || !reopenedAnswer.SourceInvalid {
		t.Fatalf("invalid state was not persisted: answer=%+v err=%v", reopenedAnswer, err)
	}
}

func TestReplaceDocumentRetiresChunksAndKeepsPublishedAnswer(t *testing.T) {
	svc, _ := newTestService(t, sampleState())

	report, err := svc.ReplaceDocument("doc-1", "", "新的第一段\n\n新的第二段")
	if err != nil {
		t.Fatalf("ReplaceDocument: %v", err)
	}
	if report.FromVersion != 1 || report.ToVersion != 2 {
		t.Fatalf("unexpected versions: %+v", report)
	}
	doc, err := svc.Document("doc-1")
	if err != nil {
		t.Fatalf("Document: %v", err)
	}
	if doc.Title != "D1" || doc.Version != 2 || doc.Status != model.DocumentActive {
		t.Fatalf("replacement did not preserve title or bump version: %+v", doc)
	}

	state := svc.Snapshot()
	for _, chunk := range state.Chunks[:2] {
		if !chunk.Retired {
			t.Fatalf("old chunk should be retired: %+v", chunk)
		}
	}
	var current int
	for _, chunk := range state.Chunks {
		if chunk.DocumentID == "doc-1" && chunk.Version == 2 && !chunk.Retired {
			current++
		}
	}
	if current != 2 {
		t.Fatalf("expected two current chunks, got %d", current)
	}
	answer, _ := svc.Answer("answer-1")
	if !answer.Published || !answer.SourceInvalid || answer.InvalidatedAt == nil {
		t.Fatalf("published answer should remain but be marked invalid: %+v", answer)
	}
}

func TestAnswerLevelCitationStillInvalidatesPublishedAnswer(t *testing.T) {
	now := sampleState().Documents[0].UpdatedAt
	state := model.State{
		Documents: []model.Document{{ID: "doc", Title: "Doc", Status: model.DocumentActive, Version: 1, UpdatedAt: now}},
		Chunks:    []model.Chunk{{ID: "chunk", DocumentID: "doc", Version: 1, Text: "source"}},
		Citations: []model.CitationSnapshot{{
			ID: "cite", AnswerID: "answer", ChunkID: "chunk", DocumentID: "doc", DocumentVersion: 1, CapturedAt: now,
		}},
		Answers: []model.Answer{{
			ID: "answer", Question: "Q", Conclusion: "A", Status: model.AnswerPublished, Published: true,
			CreatedAt: now, UpdatedAt: now,
		}},
		Caches:         []model.CacheEntry{},
		RunningQueries: []model.RunningQuery{},
		CleanupJobs:    []model.CleanupJob{},
	}
	svc, _ := newTestService(t, state)
	if _, err := svc.DeleteDocument("doc"); err != nil {
		t.Fatalf("DeleteDocument: %v", err)
	}
	answer, err := svc.Answer("answer")
	if err != nil {
		t.Fatalf("Answer: %v", err)
	}
	if !answer.Published || !answer.SourceInvalid || answer.RegeneratePath == "" {
		t.Fatalf("answer-level citation should invalidate retained answer: %+v", answer)
	}
}
