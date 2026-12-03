package app

import (
	"fmt"
	"sort"
	"time"

	"impacttrace/internal/model"
)

type CleanupOutcome struct {
	Job       model.CleanupJob `json:"job"`
	Processed int              `json:"processed"`
	Removed   int              `json:"removed,omitempty"`
	Restored  int              `json:"restored,omitempty"`
	Remaining int              `json:"remaining"`
	Protected int              `json:"protected"`
}

func (s *Service) StartCleanup(batchSize int) (CleanupOutcome, error) {
	batchSize = clampBatchSize(batchSize)
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC()
	candidates := s.staleCaches()

	job := model.CleanupJob{
		ID:                newID("cleanup"),
		Status:            model.CleanupRunning,
		BatchSize:         batchSize,
		Entries:           cloneCacheEntries(candidates),
		RemovedIDs:        []string{},
		RestoredIDs:       []string{},
		ProtectedKeys:     []string{},
		ProtectedQueryIDs: []string{},
		Batches:           []model.CleanupBatch{},
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	s.state.CleanupJobs = append(s.state.CleanupJobs, job)
	jobPtr := &s.state.CleanupJobs[len(s.state.CleanupJobs)-1]

	processed := s.processCleanupBatch(jobPtr, batchSize, now)
	refreshCleanupStatus(jobPtr)
	if err := s.persistCaches(); err != nil {
		return CleanupOutcome{}, err
	}
	if err := s.persistCleanupJobs(); err != nil {
		return CleanupOutcome{}, err
	}
	return cleanupOutcome(*jobPtr, processed), nil
}

func (s *Service) ResumeCleanup(jobID string, batchSize int) (CleanupOutcome, error) {
	batchSize = clampBatchSize(batchSize)
	s.mu.Lock()
	defer s.mu.Unlock()

	job := s.findCleanupJob(jobID)
	if job == nil {
		return CleanupOutcome{}, fmt.Errorf("%w: cleanup job %s", ErrNotFound, jobID)
	}
	if job.Status == model.CleanupRestored || job.Status == model.CleanupRestoring {
		return CleanupOutcome{}, fmt.Errorf("%w: cleanup job %s is restoring or restored", ErrInvalidInput, jobID)
	}
	now := time.Now().UTC()
	processed := s.processCleanupBatch(job, batchSize, now)
	refreshCleanupStatus(job)
	if err := s.persistCaches(); err != nil {
		return CleanupOutcome{}, err
	}
	if err := s.persistCleanupJobs(); err != nil {
		return CleanupOutcome{}, err
	}
	return cleanupOutcome(*job, processed), nil
}

func (s *Service) RestoreCleanup(jobID string, batchSize int) (CleanupOutcome, error) {
	batchSize = clampBatchSize(batchSize)
	s.mu.Lock()
	defer s.mu.Unlock()

	job := s.findCleanupJob(jobID)
	if job == nil {
		return CleanupOutcome{}, fmt.Errorf("%w: cleanup job %s", ErrNotFound, jobID)
	}
	if job.Status == model.CleanupRunning {
		return CleanupOutcome{}, fmt.Errorf("%w: finish cleanup batches before restoring", ErrInvalidInput)
	}
	if len(job.RemovedIDs) == 0 {
		return CleanupOutcome{}, fmt.Errorf("%w: cleanup job has nothing to restore", ErrInvalidInput)
	}
	now := time.Now().UTC()
	restoredSet := idSet(job.RestoredIDs)
	existingIDs := map[string]bool{}
	existingKeys := map[string]bool{}
	for _, cache := range s.state.Caches {
		existingIDs[cache.ID] = true
		existingKeys[cache.Key] = true
	}

	processed := 0
	var restoredNow []string
	removedSet := idSet(job.RemovedIDs)
	for i := range job.Entries {
		if processed >= batchSize {
			break
		}
		entry := job.Entries[i]
		if !removedSet[entry.ID] || restoredSet[entry.ID] {
			continue
		}
		processed++
		if existingIDs[entry.ID] || existingKeys[entry.Key] {
			job.RestoredIDs = append(job.RestoredIDs, entry.ID)
			continue
		}
		s.state.Caches = append(s.state.Caches, cloneCacheEntry(entry))
		existingIDs[entry.ID] = true
		existingKeys[entry.Key] = true
		restoredNow = append(restoredNow, entry.ID)
		job.RestoredIDs = append(job.RestoredIDs, entry.ID)
	}
	if processed > 0 {
		job.Batches = append(job.Batches, model.CleanupBatch{
			Index:       len(job.Batches),
			Action:      "restore",
			EntryIDs:    restoredNow,
			CompletedAt: now,
		})
		job.UpdatedAt = now
	}
	if allRestored(job) {
		job.Status = model.CleanupRestored
	} else {
		job.Status = model.CleanupRestoring
	}
	if err := s.persistCaches(); err != nil {
		return CleanupOutcome{}, err
	}
	if err := s.persistCleanupJobs(); err != nil {
		return CleanupOutcome{}, err
	}
	return cleanupOutcome(*job, processed), nil
}

func (s *Service) staleCaches() []model.CacheEntry {
	var out []model.CacheEntry
	for _, cache := range s.state.Caches {
		if cache.Stale {
			out = append(out, cache)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func queryDependsOnCache(query model.RunningQuery, cache model.CacheEntry) bool {
	for _, key := range query.CacheKeys {
		if key == cache.Key || key == cache.ID {
			return true
		}
	}
	return false
}

func (s *Service) processCleanupBatch(job *model.CleanupJob, batchSize int, now time.Time) int {
	pending, protectedKeys, protectedQueries := s.pendingAndGuarded(job)
	job.ProtectedKeys = protectedKeys
	job.ProtectedQueryIDs = protectedQueries

	processed := 0
	var removedIDs []string
	for _, entry := range pending {
		if processed >= batchSize {
			break
		}
		processed++
		s.removeCacheByID(entry.ID)
		job.RemovedIDs = append(job.RemovedIDs, entry.ID)
		removedIDs = append(removedIDs, entry.ID)
	}
	if processed > 0 {
		job.Batches = append(job.Batches, model.CleanupBatch{
			Index:       len(job.Batches),
			Action:      "remove",
			EntryIDs:    removedIDs,
			CompletedAt: now,
		})
		job.UpdatedAt = now
	}
	return processed
}

func (s *Service) pendingAndGuarded(job *model.CleanupJob) ([]model.CacheEntry, []string, []string) {
	removed := idSet(job.RemovedIDs)
	protectedKeys := map[string]bool{}
	protectedQueries := map[string]bool{}
	var pending []model.CacheEntry
	for _, entry := range job.Entries {
		if removed[entry.ID] {
			continue
		}
		blocked := false
		for _, query := range s.state.RunningQueries {
			if queryDependsOnCache(query, entry) {
				blocked = true
				protectedQueries[query.ID] = true
			}
		}
		if blocked {
			protectedKeys[entry.Key] = true
			continue
		}
		pending = append(pending, entry)
	}
	return pending, sortedKeys(protectedKeys), sortedKeys(protectedQueries)
}

func refreshCleanupStatus(job *model.CleanupJob) {
	if len(job.Entries) == 0 {
		job.Status = model.CleanupCompleted
		return
	}
	removed := idSet(job.RemovedIDs)
	allDone := true
	for _, entry := range job.Entries {
		if !removed[entry.ID] {
			allDone = false
			break
		}
	}
	if allDone {
		job.Status = model.CleanupCompleted
	} else {
		job.Status = model.CleanupRunning
	}
}

func allRestored(job *model.CleanupJob) bool {
	restored := idSet(job.RestoredIDs)
	for _, removedID := range job.RemovedIDs {
		if !restored[removedID] {
			return false
		}
	}
	return true
}

func (s *Service) findCleanupJob(id string) *model.CleanupJob {
	for i := range s.state.CleanupJobs {
		if s.state.CleanupJobs[i].ID == id {
			return &s.state.CleanupJobs[i]
		}
	}
	return nil
}

func (s *Service) removeCacheByID(id string) {
	for i := range s.state.Caches {
		if s.state.Caches[i].ID == id {
			s.state.Caches = append(s.state.Caches[:i], s.state.Caches[i+1:]...)
			return
		}
	}
}

func cleanupOutcome(job model.CleanupJob, processed int) CleanupOutcome {
	return CleanupOutcome{
		Job:       job,
		Processed: processed,
		Removed:   len(job.RemovedIDs),
		Restored:  len(job.RestoredIDs),
		Remaining: cleanupRemaining(job),
		Protected: len(job.ProtectedKeys),
	}
}

func cleanupRemaining(job model.CleanupJob) int {
	if job.Status == model.CleanupRestoring || job.Status == model.CleanupRestored {
		restored := idSet(job.RestoredIDs)
		remaining := 0
		for _, removedID := range job.RemovedIDs {
			if !restored[removedID] {
				remaining++
			}
		}
		return remaining
	}
	removed := idSet(job.RemovedIDs)
	remaining := 0
	for _, entry := range job.Entries {
		if !removed[entry.ID] {
			remaining++
		}
	}
	return remaining
}

func idSet(values []string) map[string]bool {
	set := make(map[string]bool, len(values))
	for _, value := range values {
		set[value] = true
	}
	return set
}

func sortedKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func clampBatchSize(value int) int {
	if value <= 0 {
		return 3
	}
	if value > 50 {
		return 50
	}
	return value
}

func cloneCacheEntries(entries []model.CacheEntry) []model.CacheEntry {
	out := make([]model.CacheEntry, len(entries))
	for i, entry := range entries {
		out[i] = cloneCacheEntry(entry)
	}
	return out
}

func cloneCacheEntry(entry model.CacheEntry) model.CacheEntry {
	return entry
}
