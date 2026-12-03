package app

import "impacttrace/internal/store"

func (s *Service) persistDocuments() error {
	return s.store.Save(store.DocumentsFile, s.state.Documents)
}

func (s *Service) persistChunks() error {
	return s.store.Save(store.ChunksFile, s.state.Chunks)
}

func (s *Service) persistCitations() error {
	return s.store.Save(store.CitationsFile, s.state.Citations)
}

func (s *Service) persistAnswers() error {
	return s.store.Save(store.AnswersFile, s.state.Answers)
}

func (s *Service) persistCaches() error {
	return s.store.Save(store.CachesFile, s.state.Caches)
}

func (s *Service) persistQueries() error {
	return s.store.Save(store.QueriesFile, s.state.RunningQueries)
}

func (s *Service) persistCleanupJobs() error {
	return s.store.Save(store.CleanupFile, s.state.CleanupJobs)
}
