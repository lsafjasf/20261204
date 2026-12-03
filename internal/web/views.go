package web

import (
	"sort"
	"strings"

	"impacttrace/internal/model"
)

type indexPageData struct {
	model.State
	PublicAnswers  int
	InvalidAnswers int
}

type answerPageData struct {
	Answer    model.Answer
	Citations []model.CitationSnapshot
	Created   bool
}

type cacheRow struct {
	Cache       model.CacheEntry
	Protected   bool
	ProtectedBy []string
}

type cleanupJobView struct {
	Job             model.CleanupJob
	ProgressPercent int
	Remaining       int
	CanResume       bool
	CanRestore      bool
}

type cleanupPageData struct {
	State      model.State
	StaleCount int
	CacheRows  []cacheRow
	Jobs       []cleanupJobView
}

func makeIndexData(state model.State) indexPageData {
	data := indexPageData{State: state}
	for _, answer := range state.Answers {
		if answer.Published {
			data.PublicAnswers++
		}
		if answer.SourceInvalid {
			data.InvalidAnswers++
		}
	}
	return data
}

func makeAnswerData(state model.State, answer model.Answer, created bool) answerPageData {
	data := answerPageData{Answer: answer, Created: created}
	citationIDs := map[string]bool{}
	for _, claim := range answer.Claims {
		for _, id := range claim.CitationIDs {
			citationIDs[id] = true
		}
	}
	for _, citation := range state.Citations {
		if citation.AnswerID == answer.ID || citationIDs[citation.ID] {
			data.Citations = append(data.Citations, citation)
		}
	}
	return data
}

func makeCleanupData(state model.State) cleanupPageData {
	data := cleanupPageData{State: state}
	for _, cache := range state.Caches {
		if cache.Stale {
			data.StaleCount++
		}
		var protectedBy []string
		for _, query := range state.RunningQueries {
			if queryDependsOnCache(query, cache) {
				protectedBy = append(protectedBy, query.ID)
			}
		}
		data.CacheRows = append(data.CacheRows, cacheRow{
			Cache:       cache,
			Protected:   len(protectedBy) > 0,
			ProtectedBy: protectedBy,
		})
	}
	sort.Slice(data.CacheRows, func(i, j int) bool {
		if data.CacheRows[i].Cache.Stale != data.CacheRows[j].Cache.Stale {
			return data.CacheRows[i].Cache.Stale
		}
		return data.CacheRows[i].Cache.Key < data.CacheRows[j].Cache.Key
	})

	data.Jobs = make([]cleanupJobView, len(state.CleanupJobs))
	for i, job := range state.CleanupJobs {
		data.Jobs[i] = makeCleanupJobView(job)
	}
	sort.Slice(data.Jobs, func(i, j int) bool {
		return data.Jobs[i].Job.CreatedAt.After(data.Jobs[j].Job.CreatedAt)
	})
	return data
}

func makeCleanupJobView(job model.CleanupJob) cleanupJobView {
	removed := map[string]bool{}
	for _, id := range job.RemovedIDs {
		removed[id] = true
	}
	restored := map[string]bool{}
	for _, id := range job.RestoredIDs {
		restored[id] = true
	}

	view := cleanupJobView{Job: job}
	total := len(job.Entries)
	processed := len(job.RemovedIDs)
	if job.Status == model.CleanupRestoring || job.Status == model.CleanupRestored {
		total = len(job.RemovedIDs)
		processed = len(job.RestoredIDs)
	}
	if total == 0 {
		view.ProgressPercent = 100
	} else {
		view.ProgressPercent = processed * 100 / total
		if view.ProgressPercent > 100 {
			view.ProgressPercent = 100
		}
	}
	for _, entry := range job.Entries {
		if !removed[entry.ID] {
			view.Remaining++
		}
	}
	view.CanResume = job.Status == model.CleanupRunning && view.Remaining > 0
	pendingRestore := 0
	for _, id := range job.RemovedIDs {
		if !restored[id] {
			pendingRestore++
		}
	}
	if job.Status == model.CleanupRestoring || job.Status == model.CleanupRestored {
		view.Remaining = pendingRestore
	}
	view.CanRestore = pendingRestore > 0 &&
		(job.Status == model.CleanupCompleted || job.Status == model.CleanupRestoring)
	return view
}

func queryDependsOnCache(query model.RunningQuery, cache model.CacheEntry) bool {
	for _, key := range query.CacheKeys {
		if key == cache.Key || key == cache.ID {
			return true
		}
	}
	return false
}

func splitList(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r'
	})
}
