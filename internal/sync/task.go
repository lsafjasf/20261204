package sync

import (
	"context"
	"fmt"
	"time"

	"knowledge-freshness/internal/mock"
	"knowledge-freshness/internal/model"
)

// TriggerSync creates a numbered sync task for manual or scheduled runs.
// It returns ErrBusy when the source is already synchronizing.
func (m *Manager) TriggerSync(sourceID, trigger string) (*model.SyncTask, error) {
	taskID, err := m.store.NextTaskID()
	if err != nil {
		return nil, err
	}
	task := &model.SyncTask{
		ID:        taskID,
		SourceID:  sourceID,
		Trigger:   trigger,
		StartedAt: m.clock.Now(),
	}
	storedTask := *task
	err = m.store.Mutate(func(state *model.State) error {
		src := findSource(state, sourceID)
		if src == nil {
			return fmt.Errorf("%w: %q", ErrNotFound, sourceID)
		}
		if src.RunningTaskID != 0 {
			return fmt.Errorf("%w: task %d is still running", ErrBusy, src.RunningTaskID)
		}
		src.RunningTaskID = task.ID
		src.Status = model.StatusSyncing
		state.Tasks = append(state.Tasks, &storedTask)
		return nil
	})
	if err != nil {
		return nil, err
	}
	response := storedTask
	return &response, nil
}

// RunTask executes a previously created task and persists its outcome.
func (m *Manager) RunTask(ctx context.Context, requested *model.SyncTask) {
	m.runTask(ctx, requested.ID, requested.SourceID)
}

// runTask performs the actual synchronization. On failure the existing
// index is left untouched; on recovery only added and changed documents
// are backfilled, never a full rebuild.
func (m *Manager) runTask(ctx context.Context, taskID int64, sourceID string) {
	now := m.clock.Now()
	remoteDocs, err := m.remote.List(ctx, sourceID)
	if err != nil {
		m.failTask(taskID, sourceID, err)
		return
	}

	snapshot := m.store.Snapshot()
	localDocs := docsForSource(snapshot.Documents, sourceID)
	diff := mock.Compare(sourceID, remoteDocs, localDocs, now)

	applyErr := m.store.Mutate(func(state *model.State) error {
		task := findTask(state, taskID)
		if task == nil {
			return fmt.Errorf("%w: task %d", ErrNotFound, taskID)
		}
		src := findSource(state, sourceID)
		if src == nil {
			return fmt.Errorf("%w: %q", ErrNotFound, sourceID)
		}
		index := indexDocuments(state.Documents)
		applied := 0
		for _, change := range diff.Changes {
			m.recordAffected(state, change, taskID)
			suggestion := mock.Suggest(change)
			inc := m.createIncremental(state, change, taskID, suggestion)
			// Recovery backfills only new and changed content. The local
			// index is never deleted on remote deletions or failures.
			if change.Change == model.ChangeAdded || change.Change == model.ChangeUpdated {
				doc := change.Doc
				doc.Hash = model.HashContent(doc.Content)
				doc.IndexedAt = now
				index[indexKey(doc.SourceID, doc.ID)] = &doc
				inc.Status = model.IncrementApplied
				inc.AppliedAt = &now
				applied++
			} else {
				inc.Status = model.IncrementSkipped
			}
		}

		successAt := now
		src.LastSuccessAt = &successAt
		src.LastTaskID = taskID
		src.RunningTaskID = 0
		src.Status = model.StatusFresh
		src.StaleReason = ""

		finish := now
		task.FinishedAt = &finish
		task.Success = true
		task.ChangeCount = len(diff.Changes)
		task.Applied = applied
		task.Message = fmt.Sprintf("incremental sync applied %d of %d change(s)", applied, len(diff.Changes))

		state.Documents = flattenIndex(index)
		m.resolveOpenItems(state, sourceID, now)
		return nil
	})
	if applyErr != nil {
		m.failTask(taskID, sourceID, applyErr)
	}
}

// failTask marks the task and source failed without mutating any document.
func (m *Manager) failTask(taskID int64, sourceID string, cause error) {
	now := m.clock.Now()
	_ = m.store.Mutate(func(state *model.State) error {
		task := findTask(state, taskID)
		if task == nil {
			return fmt.Errorf("%w: task %d", ErrNotFound, taskID)
		}
		finish := now
		task.FinishedAt = &finish
		task.Success = false
		task.Message = cause.Error()
		src := findSource(state, sourceID)
		if src != nil {
			src.RunningTaskID = 0
			src.Status = model.StatusFailed
			src.StaleReason = fmt.Sprintf("last sync failed: %s; existing index retained", cause.Error())
		}
		return nil
	})
}

// recordAffected persists one impacted document for the freshness page.
// Existing open records for the same document are reused instead of
// accumulating duplicates on every retry.
func (m *Manager) recordAffected(state *model.State, change model.DocChange, taskID int64) {
	for _, existing := range state.Affected {
		if existing.SourceID == change.Doc.SourceID && existing.DocID == change.Doc.ID && existing.ResolvedAt == nil {
			existing.Change = change.Change
			existing.TaskID = taskID
			existing.DetectedAt = m.clock.Now()
			existing.Suggestions = append(existing.Suggestions, mock.Suggest(change))
			return
		}
	}
	for _, existing := range state.Affected {
		if existing.SourceID == change.Doc.SourceID && existing.DocID == change.Doc.ID {
			existing.Change = change.Change
			existing.TaskID = taskID
			existing.DetectedAt = m.clock.Now()
			existing.ResolvedAt = nil
			existing.Suggestions = append(existing.Suggestions, mock.Suggest(change))
			return
		}
	}
	record := &model.AffectedDoc{
		ID:          state.NextAffectedID,
		SourceID:    change.Doc.SourceID,
		DocID:       change.Doc.ID,
		Title:       change.Doc.Title,
		Change:      change.Change,
		DetectedAt:  m.clock.Now(),
		TaskID:      taskID,
		Suggestions: []model.Suggestion{mock.Suggest(change)},
	}
	state.NextAffectedID++
	state.Affected = append(state.Affected, record)
}

// createIncremental queues the backfill work item persisted to JSON.
func (m *Manager) createIncremental(
	state *model.State,
	change model.DocChange,
	taskID int64,
	suggestion model.Suggestion,
) *model.IncrementalTask {
	inc := &model.IncrementalTask{
		ID:         state.NextIncrementID,
		SourceID:   change.Doc.SourceID,
		DocID:      change.Doc.ID,
		Title:      change.Doc.Title,
		Change:     change.Change,
		Status:     model.IncrementPending,
		CreatedAt:  m.clock.Now(),
		TaskID:     taskID,
		Suggestion: suggestion,
	}
	state.NextIncrementID++
	state.Incremental = append(state.Incremental, inc)
	return inc
}

// resolveOpenItems closes affected records whose incremental work has been
// applied. Deletion-skipped items stay open for explicit confirmation.
func (m *Manager) resolveOpenItems(state *model.State, sourceID string, now time.Time) {
	for _, affected := range state.Affected {
		if affected.SourceID != sourceID || affected.ResolvedAt != nil {
			continue
		}
		resolved := true
		for _, inc := range state.Incremental {
			if inc.SourceID != sourceID || inc.DocID != affected.DocID {
				continue
			}
			// Skipped work (e.g. remote deletion awaiting confirmation)
			// keeps the affected document open.
			if inc.Status != model.IncrementApplied {
				resolved = false
			}
		}
		if resolved {
			resolved := now
			affected.ResolvedAt = &resolved
		}
	}
}

func findSource(state *model.State, id string) *model.Source {
	for _, src := range state.Sources {
		if src.ID == id {
			return src
		}
	}
	return nil
}

func findTask(state *model.State, id int64) *model.SyncTask {
	for _, task := range state.Tasks {
		if task.ID == id {
			return task
		}
	}
	return nil
}

func docsForSource(docs []*model.Document, sourceID string) []*model.Document {
	out := make([]*model.Document, 0)
	for _, doc := range docs {
		if doc.SourceID == sourceID {
			out = append(out, doc)
		}
	}
	return out
}

func indexKey(sourceID, docID string) string {
	return sourceID + "/" + docID
}

func indexDocuments(docs []*model.Document) map[string]*model.Document {
	out := make(map[string]*model.Document, len(docs))
	for _, doc := range docs {
		out[indexKey(doc.SourceID, doc.ID)] = doc
	}
	return out
}

func flattenIndex(index map[string]*model.Document) []*model.Document {
	out := make([]*model.Document, 0, len(index))
	for _, doc := range index {
		out = append(out, doc)
	}
	return out
}
