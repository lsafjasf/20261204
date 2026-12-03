package main

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

type NotFoundError struct {
	Message string
}

func (e *NotFoundError) Error() string { return e.Message }

type ValidationError struct {
	Message string
	Issues  []string
}

func (e *ValidationError) Error() string { return e.Message }

type BlockedError struct {
	Code    string
	Message string
	Detail  any
}

func (e *BlockedError) Error() string { return e.Message }

type Service struct {
	mu    sync.RWMutex
	store *Store
	state State
}

func NewService(store *Store) *Service {
	return &Service{store: store}
}

func (s *Service) Bootstrap() error {
	state, err := s.store.Load()
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		state = seedState(time.Now().UTC())
		recomputeState(&state)
		if err := s.store.Save(state); err != nil {
			return err
		}
		s.state = state
		return nil
	}
	recomputeState(&state)
	if err := s.store.Save(state); err != nil {
		return err
	}
	s.state = state
	return nil
}

func recomputeState(state *State) {
	state.PriorityValidation = ValidatePriorities(state.Priorities)
	if state.Resolutions == nil {
		state.Resolutions = make(map[string]ConflictResolution)
	}
	state.CurrentConflicts = detectConflicts(state.Rules, state.Priorities, state.Resolutions, state.Samples)
	state.SampleValidation = validateSamples(state.Rules, state.Samples, state.CurrentConflicts, state.Priorities)
}

func (s *Service) StorePath() string { return s.store.Path() }

func (s *Service) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return snapshotFromState(s.state)
}

func snapshotFromState(state State) Snapshot {
	views := buildSampleViews(state.Rules, state.Samples, state.CurrentConflicts, state.Priorities)
	stats := SnapshotStats{
		Rules: len(state.Rules), Versions: len(state.Versions),
		MockAnswers: 0,
	}
	for _, rule := range state.Rules {
		if rule.Enabled {
			stats.EnabledRules++
		}
	}
	for _, conflict := range state.CurrentConflicts {
		if conflict.Status == ConflictOpen {
			stats.OpenConflicts++
		} else {
			stats.ResolvedConflicts++
		}
	}
	for _, view := range views {
		if view.Affected {
			stats.AffectedSamples++
		}
		stats.MockAnswers += len(view.MockAnswers)
	}
	return Snapshot{
		SchemaVersion: state.SchemaVersion, ProjectID: state.ProjectID,
		ProjectName: state.ProjectName, Priorities: clonePriorities(state.Priorities),
		PriorityValidation: state.PriorityValidation, Rules: cloneRules(state.Rules),
		Conflicts: append([]Conflict(nil), state.CurrentConflicts...),
		Samples:   views, SampleValidation: state.SampleValidation,
		Versions:           versionSummaries(state.Versions),
		PublishedVersionID: state.PublishedVersionID,
		DraftUpdatedAt:     state.DraftUpdatedAt, DraftUpdatedBy: state.DraftUpdatedBy,
		Stats: stats, Audit: append([]AuditEvent(nil), state.Audit...),
	}
}

func versionSummaries(versions []Version) []VersionSummary {
	out := make([]VersionSummary, 0, len(versions))
	for _, version := range versions {
		open := 0
		for _, conflict := range version.Conflicts {
			if conflict.Status == ConflictOpen {
				open++
			}
		}
		out = append(out, VersionSummary{
			ID: version.ID, Number: version.Number, Name: version.Name,
			Note: version.Note, Actor: version.Actor, Status: version.Status,
			PublishedAt: version.PublishedAt, RuleCount: len(version.Rules),
			ConflictCount: len(version.Conflicts), OpenConflicts: open,
			SamplePassed:  version.SampleValidation.Passed,
			PassedSamples: version.SampleValidation.PassedCount,
			TotalSamples:  version.SampleValidation.Total,
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Number > out[j].Number })
	return out
}

func (s *Service) Rule(id string) (Rule, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, rule := range s.state.Rules {
		if rule.ID == id {
			return rule, true
		}
	}
	return Rule{}, false
}

func (s *Service) Conflict(id string) (Conflict, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, conflict := range s.state.CurrentConflicts {
		if conflict.ID == id {
			return conflict, true
		}
	}
	return Conflict{}, false
}

func (s *Service) Conflicts(status string) []Conflict {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Conflict, 0, len(s.state.CurrentConflicts))
	for _, conflict := range s.state.CurrentConflicts {
		if status == "" || status == "all" || conflict.Status == status {
			out = append(out, conflict)
		}
	}
	return out
}

func (s *Service) SampleViews() []SampleView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return buildSampleViews(s.state.Rules, s.state.Samples, s.state.CurrentConflicts, s.state.Priorities)
}

func (s *Service) Version(id string) (Version, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, version := range s.state.Versions {
		if version.ID == id {
			return version, true
		}
	}
	return Version{}, false
}

func (s *Service) VersionSummaries() []VersionSummary {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return versionSummaries(s.state.Versions)
}

func (s *Service) Raw() ([]byte, error) { return s.store.Raw() }

func (s *Service) UpdateRule(id string, req UpdateRuleRequest) (RuleUpdateResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	index := -1
	for i, rule := range s.state.Rules {
		if rule.ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return RuleUpdateResult{}, &NotFoundError{Message: "规则不存在: " + id}
	}

	oldRule := s.state.Rules[index]
	beforeRules := cloneRules(s.state.Rules)
	beforeConflicts := append([]Conflict(nil), s.state.CurrentConflicts...)
	beforeViews := buildSampleViews(beforeRules, s.state.Samples, beforeConflicts, s.state.Priorities)

	candidate := cloneState(s.state)
	next := candidate.Rules[index]
	changed := make([]string, 0, 3)
	if req.Title != nil && strings.TrimSpace(*req.Title) != next.Title {
		title := strings.TrimSpace(*req.Title)
		if title == "" {
			return RuleUpdateResult{}, &ValidationError{Message: "规则标题不能为空"}
		}
		next.Title = title
		changed = append(changed, "title")
	}
	if req.Text != nil && *req.Text != next.Text {
		text := strings.TrimSpace(*req.Text)
		if text == "" {
			return RuleUpdateResult{}, &ValidationError{Message: "规则内容不能为空"}
		}
		next.Text = text
		changed = append(changed, "text")
	}
	if req.Enabled != nil && *req.Enabled != next.Enabled {
		next.Enabled = *req.Enabled
		changed = append(changed, "enabled")
	}
	if len(changed) == 0 {
		return RuleUpdateResult{
			RuleID: id, Summary: "规则内容没有变化。", SampleValidation: candidate.SampleValidation,
			AffectedSamples: []ImpactSample{}, SavedAt: time.Now().UTC(),
		}, nil
	}
	now := time.Now().UTC()
	next.UpdatedAt = now
	next.UpdatedBy = actorOr(req.Actor, "本地编辑者")
	candidate.Rules[index] = next
	candidate.PriorityValidation = ValidatePriorities(candidate.Priorities)
	candidate.CurrentConflicts = detectConflicts(candidate.Rules, candidate.Priorities, candidate.Resolutions, candidate.Samples)
	candidate.SampleValidation = validateSamples(candidate.Rules, candidate.Samples, candidate.CurrentConflicts, candidate.Priorities)
	candidate.DraftUpdatedAt = now
	candidate.DraftUpdatedBy = next.UpdatedBy

	afterViews := buildSampleViews(candidate.Rules, candidate.Samples, candidate.CurrentConflicts, candidate.Priorities)
	topics := changedTopics(oldRule, next)
	impacts := buildImpactSamples(beforeViews, afterViews, beforeConflicts, candidate.CurrentConflicts, topics, id, candidate.Samples)
	newIDs, clearedIDs := conflictDelta(beforeConflicts, candidate.CurrentConflicts)
	changedAnswers := 0
	for _, impact := range impacts {
		if impact.AnswerChanged {
			changedAnswers++
		}
	}
	summary := fmt.Sprintf("已保存 %s 的 %s；受影响样例 %d 个，回答变化 %d 个。",
		id, strings.Join(changed, " / "), len(impacts), changedAnswers)
	if len(newIDs) > 0 {
		summary += fmt.Sprintf(" 新增冲突 %d 个。", len(newIDs))
	}
	if len(clearedIDs) > 0 {
		summary += fmt.Sprintf(" 清除冲突 %d 个。", len(clearedIDs))
	}
	candidate.Audit = append(candidate.Audit, AuditEvent{
		At: now, Action: "rule.update", Actor: next.UpdatedBy,
		Detail: map[string]any{
			"ruleId": id, "fields": changed, "newConflicts": newIDs,
			"clearedConflicts": clearedIDs, "affectedSamples": len(impacts),
		},
	})
	if err := s.store.Save(candidate); err != nil {
		return RuleUpdateResult{}, err
	}
	s.state = candidate
	return RuleUpdateResult{
		RuleID: id, ChangedFields: changed, Summary: summary,
		NewConflictIDs: newIDs, ResolvedConflictIDs: clearedIDs,
		AffectedSamples: impacts, AffectedCount: len(impacts),
		ChangedAnswerCount: changedAnswers, SampleValidation: candidate.SampleValidation,
		SavedAt: now,
	}, nil
}

func actorOr(actor, fallback string) string {
	if strings.TrimSpace(actor) == "" {
		return fallback
	}
	return strings.TrimSpace(actor)
}

func clonePriorities(input PriorityTable) PriorityTable {
	out := make(PriorityTable, len(input))
	for scope, priority := range input {
		out[scope] = priority
	}
	return out
}

func cloneState(input State) State {
	out := input
	out.Priorities = clonePriorities(input.Priorities)
	out.Rules = cloneRules(input.Rules)
	out.Resolutions = cloneResolutions(input.Resolutions)
	out.CurrentConflicts = append([]Conflict(nil), input.CurrentConflicts...)
	out.Versions = cloneVersions(input.Versions)
	out.Audit = append([]AuditEvent(nil), input.Audit...)
	return out
}

func cloneVersions(versions []Version) []Version {
	out := make([]Version, len(versions))
	for i, version := range versions {
		out[i] = version
		out[i].Rules = cloneRules(version.Rules)
		out[i].Conflicts = append([]Conflict(nil), version.Conflicts...)
		out[i].Resolutions = cloneResolutions(version.Resolutions)
		out[i].Priorities = clonePriorities(version.Priorities)
	}
	return out
}
