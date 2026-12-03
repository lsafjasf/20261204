package app

import (
	"fmt"
	"strings"
	"time"

	"impacttrace/internal/model"
)

func (s *Service) StartQuery(text string, cacheKeys, citationIDs, documentIDs []string) (model.RunningQuery, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return model.RunningQuery{}, fmt.Errorf("%w: query text is required", ErrInvalidInput)
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	query := model.RunningQuery{
		ID:          newID("query"),
		Text:        text,
		CacheKeys:   normalizeStrings(cacheKeys),
		CitationIDs: normalizeStrings(citationIDs),
		DocumentIDs: normalizeStrings(documentIDs),
		StartedAt:   time.Now().UTC(),
	}
	s.state.RunningQueries = append(s.state.RunningQueries, query)
	if err := s.persistQueries(); err != nil {
		s.state.RunningQueries = s.state.RunningQueries[:len(s.state.RunningQueries)-1]
		return model.RunningQuery{}, err
	}
	return query, nil
}

func (s *Service) FinishQuery(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	index := -1
	for i := range s.state.RunningQueries {
		if s.state.RunningQueries[i].ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return fmt.Errorf("%w: running query %s", ErrNotFound, id)
	}
	s.state.RunningQueries = append(s.state.RunningQueries[:index], s.state.RunningQueries[index+1:]...)
	return s.persistQueries()
}

func normalizeStrings(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}
