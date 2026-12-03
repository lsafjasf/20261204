package app

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"impacttrace/internal/impact"
	"impacttrace/internal/model"
	"impacttrace/internal/store"
)

var (
	ErrNotFound     = errors.New("not found")
	ErrInvalidInput = errors.New("invalid input")
)

type Options struct {
	SeedDemo bool
	Initial  *model.State
	Judge    impact.Judge
}

type Service struct {
	mu    sync.RWMutex
	store *store.Store
	state model.State
	judge impact.Judge
}

func New(dir string, opts Options) (*Service, error) {
	judge := opts.Judge
	if judge == nil {
		judge = impact.NewLocalMock()
	}
	s := &Service{
		store: store.New(dir),
		judge: judge,
	}

	if opts.Initial != nil {
		s.state = *opts.Initial
		s.normalize()
		if err := s.persistAll(); err != nil {
			return nil, err
		}
		return s, nil
	}

	hasData := s.store.Exists(store.DocumentsFile) ||
		s.store.Exists(store.ChunksFile) ||
		s.store.Exists(store.CitationsFile) ||
		s.store.Exists(store.AnswersFile)
	if err := s.load(); err != nil {
		return nil, err
	}
	if !hasData && opts.SeedDemo {
		s.state = seedState()
		s.normalize()
	}
	if err := s.persistAll(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Service) load() error {
	items := []struct {
		name string
		dst  any
	}{
		{store.DocumentsFile, &s.state.Documents},
		{store.ChunksFile, &s.state.Chunks},
		{store.CitationsFile, &s.state.Citations},
		{store.AnswersFile, &s.state.Answers},
		{store.CachesFile, &s.state.Caches},
		{store.QueriesFile, &s.state.RunningQueries},
		{store.CleanupFile, &s.state.CleanupJobs},
	}
	for _, item := range items {
		if _, err := s.store.Load(item.name, item.dst); err != nil {
			return err
		}
	}
	s.normalize()
	return nil
}

func (s *Service) normalize() {
	if s.state.Documents == nil {
		s.state.Documents = []model.Document{}
	}
	if s.state.Chunks == nil {
		s.state.Chunks = []model.Chunk{}
	}
	if s.state.Citations == nil {
		s.state.Citations = []model.CitationSnapshot{}
	}
	if s.state.Answers == nil {
		s.state.Answers = []model.Answer{}
	}
	if s.state.Caches == nil {
		s.state.Caches = []model.CacheEntry{}
	}
	if s.state.RunningQueries == nil {
		s.state.RunningQueries = []model.RunningQuery{}
	}
	if s.state.CleanupJobs == nil {
		s.state.CleanupJobs = []model.CleanupJob{}
	}
	for i := range s.state.Answers {
		if s.state.Answers[i].RegeneratePath == "" {
			s.state.Answers[i].RegeneratePath = answerPath(s.state.Answers[i].ID)
		}
	}
}

func (s *Service) persistAll() error {
	if err := s.store.Save(store.DocumentsFile, s.state.Documents); err != nil {
		return err
	}
	if err := s.store.Save(store.ChunksFile, s.state.Chunks); err != nil {
		return err
	}
	if err := s.store.Save(store.CitationsFile, s.state.Citations); err != nil {
		return err
	}
	if err := s.store.Save(store.AnswersFile, s.state.Answers); err != nil {
		return err
	}
	if err := s.store.Save(store.CachesFile, s.state.Caches); err != nil {
		return err
	}
	if err := s.store.Save(store.QueriesFile, s.state.RunningQueries); err != nil {
		return err
	}
	return s.store.Save(store.CleanupFile, s.state.CleanupJobs)
}

func (s *Service) Snapshot() model.State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneState(s.state)
}

func cloneState(state model.State) model.State {
	data, err := json.Marshal(state)
	if err != nil {
		return state
	}
	var out model.State
	if err := json.Unmarshal(data, &out); err != nil {
		return state
	}
	return out
}

func (s *Service) Document(id string) (model.Document, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, doc := range s.state.Documents {
		if doc.ID == id {
			return doc, nil
		}
	}
	return model.Document{}, fmt.Errorf("%w: document %s", ErrNotFound, id)
}

func (s *Service) Answer(id string) (model.Answer, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, answer := range s.state.Answers {
		if answer.ID == id {
			return answer, nil
		}
	}
	return model.Answer{}, fmt.Errorf("%w: answer %s", ErrNotFound, id)
}

func (s *Service) answerCitations(answer model.Answer) []model.CitationSnapshot {
	ids := map[string]bool{}
	for _, claim := range answer.Claims {
		for _, citationID := range claim.CitationIDs {
			ids[citationID] = true
		}
	}
	var out []model.CitationSnapshot
	for _, citation := range s.state.Citations {
		if ids[citation.ID] || citation.AnswerID == answer.ID {
			out = append(out, citation)
		}
	}
	return out
}

func newID(prefix string) string {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	}
	return prefix + "-" + hex.EncodeToString(buf)
}

func answerPath(answerID string) string {
	return "/answers/" + answerID + "/regenerate"
}
