package app

import (
	"fmt"
	"strings"
	"time"

	"impacttrace/internal/model"
)

type ClaimVerdict struct {
	AnswerID string `json:"answer_id"`
	ClaimID  string `json:"claim_id"`
	Status   string `json:"status"`
	Reason   string `json:"reason,omitempty"`
}

type ImpactReport struct {
	Operation      string         `json:"operation"`
	DocumentID     string         `json:"document_id"`
	FromVersion    int            `json:"from_version"`
	ToVersion      int            `json:"to_version"`
	ChunkIDs       []string       `json:"chunk_ids"`
	CitationIDs    []string       `json:"citation_ids"`
	AnswerIDs      []string       `json:"answer_ids"`
	ClaimVerdicts  []ClaimVerdict `json:"claim_verdicts"`
	StaleCacheKeys []string       `json:"stale_cache_keys"`
}

func (s *Service) DeleteDocument(id string) (ImpactReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	index := -1
	for i := range s.state.Documents {
		if s.state.Documents[i].ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return ImpactReport{}, fmt.Errorf("%w: document %s", ErrNotFound, id)
	}
	now := time.Now().UTC()
	doc := &s.state.Documents[index]
	if doc.Status == model.DocumentDeleted {
		return ImpactReport{
			Operation:   "delete",
			DocumentID:  id,
			FromVersion: doc.Version,
			ToVersion:   doc.Version,
		}, nil
	}
	fromVersion := doc.Version
	doc.Status = model.DocumentDeleted
	doc.UpdatedAt = now

	report := s.applyDocumentImpact(id, "delete", fromVersion, fromVersion,
		fmt.Sprintf("来源文档已删除（版本 %d）", fromVersion), now)
	if err := s.persistDocuments(); err != nil {
		return ImpactReport{}, err
	}
	if err := s.persistChunks(); err != nil {
		return ImpactReport{}, err
	}
	if err := s.persistCitations(); err != nil {
		return ImpactReport{}, err
	}
	if err := s.persistAnswers(); err != nil {
		return ImpactReport{}, err
	}
	if err := s.persistCaches(); err != nil {
		return ImpactReport{}, err
	}
	return report, nil
}

func (s *Service) ReplaceDocument(id, title, content string) (ImpactReport, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return ImpactReport{}, fmt.Errorf("%w: content is required", ErrInvalidInput)
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	index := -1
	for i := range s.state.Documents {
		if s.state.Documents[i].ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return ImpactReport{}, fmt.Errorf("%w: document %s", ErrNotFound, id)
	}
	now := time.Now().UTC()
	doc := &s.state.Documents[index]
	fromVersion := doc.Version
	toVersion := fromVersion + 1

	if newTitle := strings.TrimSpace(title); newTitle != "" {
		doc.Title = newTitle
	} else if doc.Title == "" {
		doc.Title = id
	}
	doc.Status = model.DocumentActive
	doc.PreviousVersion = fromVersion
	doc.Version = toVersion
	doc.UpdatedAt = now

	for i := range s.state.Chunks {
		if s.state.Chunks[i].DocumentID == id && !s.state.Chunks[i].Retired {
			s.state.Chunks[i].Retired = true
		}
	}
	for ordinal, text := range splitChunks(content) {
		s.state.Chunks = append(s.state.Chunks, model.Chunk{
			ID:         newID("chunk"),
			DocumentID: id,
			Version:    toVersion,
			Ordinal:    ordinal,
			Text:       text,
		})
	}

	reason := fmt.Sprintf("来源文档已替换（v%d -> v%d）", fromVersion, toVersion)
	report := s.applyDocumentImpact(id, "replace", fromVersion, toVersion, reason, now)
	if err := s.persistDocuments(); err != nil {
		return ImpactReport{}, err
	}
	if err := s.persistChunks(); err != nil {
		return ImpactReport{}, err
	}
	if err := s.persistCitations(); err != nil {
		return ImpactReport{}, err
	}
	if err := s.persistAnswers(); err != nil {
		return ImpactReport{}, err
	}
	if err := s.persistCaches(); err != nil {
		return ImpactReport{}, err
	}
	return report, nil
}

func (s *Service) applyDocumentImpact(docID, operation string, fromVersion, toVersion int,
	reason string, now time.Time) ImpactReport {

	report := ImpactReport{
		Operation:   operation,
		DocumentID:  docID,
		FromVersion: fromVersion,
		ToVersion:   toVersion,
	}
	affectedChunks := map[string]bool{}
	for _, chunk := range s.state.Chunks {
		if chunk.DocumentID == docID && (chunk.Retired || chunk.Version <= fromVersion) {
			affectedChunks[chunk.ID] = true
			report.ChunkIDs = append(report.ChunkIDs, chunk.ID)
		}
	}

	affectedCitations := map[string]bool{}
	for i := range s.state.Citations {
		citation := &s.state.Citations[i]
		if citation.DocumentID != docID && !affectedChunks[citation.ChunkID] {
			continue
		}
		affectedCitations[citation.ID] = true
		report.CitationIDs = append(report.CitationIDs, citation.ID)
		citation.Invalid = true
		citation.InvalidReason = reason
	}

	affectedAnswers := map[string]bool{}
	for _, citation := range s.state.Citations {
		if affectedCitations[citation.ID] {
			affectedAnswers[citation.AnswerID] = true
		}
	}

	for i := range s.state.Answers {
		answer := &s.state.Answers[i]
		if !affectedAnswers[answer.ID] {
			continue
		}
		report.AnswerIDs = append(report.AnswerIDs, answer.ID)
		answerCitations := map[string]bool{}
		for _, citationID := range answerClaimCitations(*answer) {
			if affectedCitations[citationID] {
				answerCitations[citationID] = true
			}
		}
		for _, citation := range s.state.Citations {
			if citation.AnswerID == answer.ID && affectedCitations[citation.ID] {
				answerCitations[citation.ID] = true
			}
		}
		sourceAffected := len(answerCitations) > 0
		verdicts := s.judge.Judge(answer.Question, answer.Claims, answerCitations)
		invalid := false
		for _, verdict := range verdicts {
			report.ClaimVerdicts = append(report.ClaimVerdicts, ClaimVerdict{
				AnswerID: answer.ID,
				ClaimID:  verdict.ClaimID,
				Status:   verdict.Status,
				Reason:   verdict.Reason,
			})
			for j := range answer.Claims {
				if answer.Claims[j].ID != verdict.ClaimID {
					continue
				}
				if verdict.Status == model.ClaimSourceInvalid || answer.Claims[j].Status == "" {
					answer.Claims[j].Status = verdict.Status
					answer.Claims[j].Reason = verdict.Reason
				}
				if answer.Claims[j].Status == model.ClaimSourceInvalid {
					invalid = true
				}
			}
		}
		if invalid || sourceAffected {
			answer.SourceInvalid = true
			answer.InvalidReason = reason
			answer.InvalidatedAt = &now
			answer.UpdatedAt = now
			answer.RegeneratePath = answerPath(answer.ID)
		}
	}

	for i := range s.state.Caches {
		cache := &s.state.Caches[i]
		if cache.DocumentID != docID && !affectedChunks[cache.ChunkID] {
			continue
		}
		cache.Stale = true
		cache.StaleReason = reason
		report.StaleCacheKeys = append(report.StaleCacheKeys, cache.Key)
	}
	return report
}

func answerClaimCitations(answer model.Answer) []string {
	var ids []string
	for _, claim := range answer.Claims {
		ids = append(ids, claim.CitationIDs...)
	}
	return ids
}
