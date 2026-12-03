package memory

import (
	"encoding/json"
	"fmt"
	"path/filepath"
)

const (
	migrationVersion = "v1-to-v2"
	archiveVersionV2 = "v2"
)

// Field labels for the review queue (Chinese UI labels).
var fieldLabels = map[string]string{
	"scope":       "作用域",
	"content":     "记忆内容",
	"valid_from":  "有效期起",
	"valid_until": "有效期止",
}

// FieldDiff describes one diverging field in a preview item.
type FieldDiff struct {
	Field string `json:"field"`
	Label string `json:"label"`
}

// DiffItem is one legacy record's preview outcome.
type DiffItem struct {
	LegacyID string      `json:"legacy_id"`
	MemoryID string      `json:"memory_id"`
	Action   string      `json:"action"` // insert | unchanged | conflict | skipped_deleted
	Diffs    []FieldDiff `json:"diffs,omitempty"`
	Reason   string      `json:"reason,omitempty"`
}

// Preview is the non-writing migration plan.
type Preview struct {
	SnapshotID       string     `json:"snapshot_id"`
	SnapshotFile     string     `json:"snapshot_file"`
	Total            int        `json:"total"`
	Insert           int        `json:"insert"`
	Unchanged        int        `json:"unchanged"`
	ConflictMemories int        `json:"conflict_memories"`
	ConflictFields   int        `json:"conflict_fields"`
	SkippedDeleted   int        `json:"skipped_deleted"`
	Items            []DiffItem `json:"items"`
}

// PlanMigration computes the preview without writing anything.
func (s *Service) PlanMigration() (*Preview, error) {
	snap, err := s.legacy.Load()
	if err != nil {
		return nil, err
	}
	st := s.store.StateSnapshot()
	return buildPreview(snap, &st), nil
}

func buildPreview(snap *LegacySnapshot, st *State) *Preview {
	p := &Preview{
		SnapshotID:   snap.SnapshotID,
		SnapshotFile: filepath.ToSlash(filepath.Join(legacyDir, legacySnapshotName)),
		Items:        []DiffItem{},
	}
	for _, lm := range snap.Memories {
		p.Total++
		mid := legacyMemoryID(lm.MemoryID)
		item := DiffItem{LegacyID: lm.MemoryID, MemoryID: mid}
		if _, tomb := findTombstone(st, mid); tomb != nil {
			item.Action = "skipped_deleted"
			item.Reason = "target memory was cleared (tombstone); migration must not restore it"
			p.SkippedDeleted++
			p.Items = append(p.Items, item)
			continue
		}
		candidate := MapToMemory(snap, lm, timestamp())
		_, current := findMemory(st, mid)
		if current == nil {
			item.Action = "insert"
			p.Insert++
			p.Items = append(p.Items, item)
			continue
		}
		diffs := diffMemoryFields(current, &candidate)
		if len(diffs) == 0 {
			item.Action = "unchanged"
			p.Unchanged++
		} else {
			item.Action = "conflict"
			item.Diffs = diffs
			p.ConflictMemories++
			p.ConflictFields += len(diffs)
		}
		p.Items = append(p.Items, item)
	}
	return p
}

// fieldDiff is the internal comparison result carrying values.
type fieldDiff struct {
	field          string
	currentValue   any
	candidateValue any
}

func diffMemoryFields(cur, cand *Memory) []FieldDiff {
	diffs := compareFields(cur, cand)
	out := make([]FieldDiff, 0, len(diffs))
	for _, d := range diffs {
		out = append(out, FieldDiff{Field: d.field, Label: fieldLabels[d.field]})
	}
	return out
}

func compareFields(cur, cand *Memory) []fieldDiff {
	var out []fieldDiff
	if !scopeEqual(cur.Scope, cand.Scope) {
		out = append(out, fieldDiff{
			field:          "scope",
			currentValue:   scopeValueMap(cur.Scope),
			candidateValue: scopeValueMap(cand.Scope),
		})
	}
	if cur.Content != cand.Content {
		out = append(out, fieldDiff{field: "content", currentValue: cur.Content, candidateValue: cand.Content})
	}
	if !sameInstant(cur.ValidFrom, cand.ValidFrom) {
		out = append(out, fieldDiff{field: "valid_from", currentValue: cur.ValidFrom, candidateValue: normalizeUTC(cand.ValidFrom)})
	}
	if !sameInstant(cur.ValidUntil, cand.ValidUntil) {
		out = append(out, fieldDiff{
			field:          "valid_until",
			currentValue:   cur.ValidUntil,
			candidateValue: candidateTimeValue(cand.ValidUntil),
		})
	}
	return out
}

// scopeValueMap renders scope values with id first so JSON map encoding
// matches the archived conflict payload shape (keys sorted alphabetically
// by encoding/json anyway).
func scopeValueMap(sc Scope) map[string]string {
	return map[string]string{"id": sc.ID, "type": sc.Type}
}

func scopeEqual(a, b Scope) bool { return a.Type == b.Type && a.ID == b.ID }

// RunMigration executes one v1 -> v2 migration against the frozen snapshot.
// It writes a pre-migration rollback snapshot, applies inserts, queues field
// conflicts for review and archives run/conflict/rollback JSON by version.
func (s *Service) RunMigration() (*MigrationRun, error) {
	snap, err := s.legacy.Load()
	if err != nil {
		return nil, err
	}

	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	st := &s.store.state

	runID := newRunID()
	startedAt := timestamp()
	run := &MigrationRun{
		Format:               "lt-migration-run",
		ID:                   runID,
		Version:              migrationVersion,
		ArchiveVersion:       archiveVersionV2,
		FromSchema:           1,
		ToSchema:             2,
		SnapshotID:           snap.SnapshotID,
		SnapshotFile:         filepath.ToSlash(filepath.Join(legacyDir, legacySnapshotName)),
		StartedAt:            startedAt,
		Status:               "completed",
		SkippedDeleted:       []SkippedDeleted{},
		Conflicts:            []Conflict{},
		ConflictArchiveFile:  filepath.ToSlash(filepath.Join(conflictsDirV2, runID+".json")),
		RollbackSnapshotFile: filepath.ToSlash(filepath.Join(rollbackDirV2, runID+".json")),
	}

	backup := RollbackSnapshot{
		Format:     "lt-rollback-snapshot",
		Version:    archiveVersionV2,
		Migration:  migrationVersion,
		RunID:      runID,
		CreatedAt:  timestamp(),
		Reason:     "pre-migration state backup",
		AppliedIDs: []string{},
		State:      cloneState(*st),
	}

	for _, lm := range snap.Memories {
		run.TotalLegacy++
		mid := legacyMemoryID(lm.MemoryID)
		if _, tomb := findTombstone(st, mid); tomb != nil {
			run.SkippedDeleted = append(run.SkippedDeleted, SkippedDeleted{
				MemoryID:    mid,
				LegacyID:    lm.MemoryID,
				SessionID:   lm.SessionID,
				Reason:      "target memory was cleared (tombstone); migration must not restore it",
				TombstoneAt: tomb.DeletedAt,
			})
			continue
		}
		candidate := MapToMemory(snap, lm, startedAt)
		_, current := findMemory(st, mid)
		if current == nil {
			st.Memories = append(st.Memories, candidate)
			backup.AppliedIDs = append(backup.AppliedIDs, mid)
			run.Inserted++
			continue
		}
		diffs := compareFields(current, &candidate)
		if len(diffs) == 0 {
			run.Unchanged++
			continue
		}
		for _, d := range diffs {
			run.Conflicts = append(run.Conflicts, Conflict{
				ID:              newConflictID(),
				RunID:           runID,
				MemoryID:        mid,
				LegacyID:        lm.MemoryID,
				SessionID:       lm.SessionID,
				Field:           d.field,
				FieldLabel:      fieldLabels[d.field],
				CurrentValue:    d.currentValue,
				CandidateValue:  d.candidateValue,
				CandidateMemory: candidate,
				Status:          "pending",
				CreatedAt:       startedAt,
			})
			run.ConflictFieldCount++
		}
	}

	st.UpdatedAt = timestamp()
	if err := s.store.writeJSONAtomic(s.store.path(stateFile), *st); err != nil {
		return nil, err
	}
	if err := s.store.writeJSONAtomic(s.store.path(run.RollbackSnapshotFile), backup); err != nil {
		return nil, err
	}
	archive := ConflictArchive{
		Format:      "lt-conflict-archive",
		Version:     archiveVersionV2,
		Migration:   migrationVersion,
		RunID:       runID,
		SnapshotID:  snap.SnapshotID,
		GeneratedAt: timestamp(),
		Conflicts:   run.Conflicts,
	}
	if err := s.store.writeJSONAtomic(s.store.path(run.ConflictArchiveFile), archive); err != nil {
		return nil, err
	}
	run.FinishedAt = timestamp()
	if err := s.writeRunFileLocked(run); err != nil {
		return nil, err
	}
	return run, nil
}

func (s *Service) writeRunFileLocked(run *MigrationRun) error {
	rel := filepath.ToSlash(filepath.Join(runsDir, run.ID+".json"))
	return s.store.writeJSONAtomic(s.store.path(rel), run)
}

// ListRuns returns all migration runs, oldest first.
func (s *Service) ListRuns() ([]MigrationRun, error) {
	entries, err := readDirJSON(s.store.path(runsDir))
	if err != nil {
		return nil, err
	}
	runs := make([]MigrationRun, 0, len(entries))
	for _, name := range entries {
		var run MigrationRun
		if err := s.store.ReadJSON(filepath.ToSlash(filepath.Join(runsDir, name)), &run); err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	sortRunsByStart(runs)
	return runs, nil
}

// GetRun loads one run record.
func (s *Service) GetRun(runID string) (*MigrationRun, error) {
	var run MigrationRun
	rel := filepath.ToSlash(filepath.Join(runsDir, runID+".json"))
	if err := s.store.ReadJSON(rel, &run); err != nil {
		if isNotExist(err) {
			return nil, fmt.Errorf("%w: run %s", ErrNotFound, runID)
		}
		return nil, err
	}
	return &run, nil
}

// ResolveConflict applies a review decision to the live memory and rewrites
// the run record and the versioned conflict archive.
func (s *Service) ResolveConflict(runID, conflictID, decision string, customValue any, note string) (*MigrationRun, error) {
	if decision != "candidate" && decision != "current" && decision != "custom" {
		return nil, fmt.Errorf("%w: decision must be candidate|current|custom", ErrValidation)
	}
	run, err := s.GetRun(runID)
	if err != nil {
		return nil, err
	}
	if run.Status == "rolled_back" {
		return nil, fmt.Errorf("%w: run %s", ErrRunRolledBack, runID)
	}

	s.store.mu.Lock()
	defer s.store.mu.Unlock()

	var target *Conflict
	for i := range run.Conflicts {
		if run.Conflicts[i].ID == conflictID {
			target = &run.Conflicts[i]
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("%w: conflict %s", ErrNotFound, conflictID)
	}
	if target.Status != "pending" {
		return nil, fmt.Errorf("%w: %s already %s", ErrConflictResolved, conflictID, target.Status)
	}

	st := &s.store.state
	_, mem := findMemory(st, target.MemoryID)
	if mem == nil {
		return nil, fmt.Errorf("%w: memory %s missing", ErrNotFound, target.MemoryID)
	}

	switch decision {
	case "current":
		// Keep the existing v2 value: nothing to apply.
	case "candidate":
		applyCandidate(mem, target)
	case "custom":
		if err := applyCustom(mem, target.Field, customValue); err != nil {
			return nil, err
		}
	}

	switch decision {
	case "current":
		target.Status = "resolved_current"
	case "candidate":
		target.Status = "resolved_candidate"
	case "custom":
		target.Status = "resolved_custom"
	}
	target.Decision = decision
	target.Note = note
	target.ResolvedAt = timestamp()
	mem.Revision++
	mem.UpdatedAt = target.ResolvedAt

	st.UpdatedAt = timestamp()
	if err := s.store.writeJSONAtomic(s.store.path(stateFile), *st); err != nil {
		return nil, err
	}
	archive := ConflictArchive{
		Format:      "lt-conflict-archive",
		Version:     archiveVersionV2,
		Migration:   migrationVersion,
		RunID:       runID,
		SnapshotID:  run.SnapshotID,
		GeneratedAt: timestamp(),
		Conflicts:   run.Conflicts,
	}
	if err := s.store.writeJSONAtomic(s.store.path(run.ConflictArchiveFile), archive); err != nil {
		return nil, err
	}
	if err := s.writeRunFileLocked(run); err != nil {
		return nil, err
	}
	return run, nil
}

func applyCandidate(mem *Memory, c *Conflict) {
	switch c.Field {
	case "scope":
		mem.Scope = c.CandidateMemory.Scope
	case "content":
		mem.Content = c.CandidateMemory.Content
	case "valid_from":
		mem.ValidFrom = c.CandidateMemory.ValidFrom
	case "valid_until":
		// Preserve the snapshot's original timestamp text/offset.
		mem.ValidUntil = c.CandidateMemory.ValidUntil
	}
}

func applyCustom(mem *Memory, field string, value any) error {
	switch field {
	case "content":
		text, ok := value.(string)
		if !ok || text == "" {
			return fmt.Errorf("%w: custom content must be a non-empty string", ErrValidation)
		}
		mem.Content = text
	case "scope":
		sc, err := scopeFromValue(value)
		if err != nil {
			return err
		}
		mem.Scope = sc
	case "valid_from", "valid_until":
		text, ok := value.(string)
		if !ok || text == "" {
			return fmt.Errorf("%w: custom %s must be an RFC3339 string", ErrValidation, field)
		}
		if _, ok := parseTime(text); !ok {
			return fmt.Errorf("%w: custom %s is not a valid RFC3339 timestamp", ErrValidation, field)
		}
		if field == "valid_from" {
			mem.ValidFrom = text
		} else {
			mem.ValidUntil = text
		}
	default:
		return fmt.Errorf("%w: field %s cannot be customized", ErrValidation, field)
	}
	return nil
}

func scopeFromValue(value any) (Scope, error) {
	switch v := value.(type) {
	case Scope:
		return v, nil
	case map[string]string:
		return Scope{Type: v["type"], ID: v["id"]}, nil
	case map[string]any:
		sc := Scope{}
		if t, ok := v["type"].(string); ok {
			sc.Type = t
		}
		if id, ok := v["id"].(string); ok {
			sc.ID = id
		}
		if sc.Type == "" || sc.ID == "" {
			return Scope{}, fmt.Errorf("%w: scope needs type and id", ErrValidation)
		}
		return sc, nil
	case string:
		var sc Scope
		if err := json.Unmarshal([]byte(v), &sc); err != nil {
			return Scope{}, fmt.Errorf("%w: scope JSON parse: %v", ErrValidation, err)
		}
		if sc.Type == "" || sc.ID == "" {
			return Scope{}, fmt.Errorf("%w: scope needs type and id", ErrValidation)
		}
		return sc, nil
	default:
		return Scope{}, fmt.Errorf("%w: scope value must be an object", ErrValidation)
	}
}

// RollbackRun restores the pre-migration state captured in the run's
// versioned rollback snapshot and marks the run rolled_back.
func (s *Service) RollbackRun(runID string) (*MigrationRun, error) {
	run, err := s.GetRun(runID)
	if err != nil {
		return nil, err
	}
	if run.Status == "rolled_back" {
		return nil, fmt.Errorf("%w: run %s", ErrRunRolledBack, runID)
	}
	var snap RollbackSnapshot
	if err := s.store.ReadJSON(run.RollbackSnapshotFile, &snap); err != nil {
		return nil, fmt.Errorf("memory: read rollback snapshot: %w", err)
	}

	s.store.mu.Lock()
	defer s.store.mu.Unlock()

	if err := s.store.replaceState(snap.State); err != nil {
		return nil, err
	}
	run.Status = "rolled_back"
	run.Rollback = &RollbackInfo{
		At:                 timestamp(),
		RestoredMemories:   len(snap.State.Memories),
		RestoredTombstones: len(snap.State.Tombstones),
		SnapshotFile:       run.RollbackSnapshotFile,
	}
	if err := s.writeRunFileLocked(run); err != nil {
		return nil, err
	}
	return run, nil
}
