package main

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

func (s *Service) Publish(req PublishRequest) (PublishResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	candidate := cloneState(s.state)
	candidate.PriorityValidation = ValidatePriorities(candidate.Priorities)
	if !candidate.PriorityValidation.Valid {
		return PublishResult{}, &BlockedError{
			Code: "PRIORITY_VALIDATION_FAILED", Message: "指令层优先级未通过标准库校验，禁止发布。",
			Detail: candidate.PriorityValidation,
		}
	}
	candidate.CurrentConflicts = detectConflicts(candidate.Rules, candidate.Priorities, candidate.Resolutions, candidate.Samples)
	candidate.SampleValidation = validateSamples(candidate.Rules, candidate.Samples, candidate.CurrentConflicts, candidate.Priorities)
	open := openConflicts(candidate.CurrentConflicts)
	if len(open) > 0 {
		return PublishResult{}, &BlockedError{
			Code: "UNRESOLVED_CONFLICTS", Message: fmt.Sprintf("仍有 %d 个未解决冲突，发布已阻止。", len(open)),
			Detail: map[string]any{
				"conflicts": open, "sampleValidation": candidate.SampleValidation,
				"priorityValidation": candidate.PriorityValidation,
			},
		}
	}
	if !candidate.SampleValidation.Passed {
		return PublishResult{}, &BlockedError{
			Code: "SAMPLE_VALIDATION_FAILED", Message: "本地 mock 样例集合未通过，发布已阻止。",
			Detail: candidate.SampleValidation,
		}
	}

	now := time.Now().UTC()
	number := 1
	for _, version := range candidate.Versions {
		if version.Number >= number {
			number = version.Number + 1
		}
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = fmt.Sprintf("v%d 发布版本", number)
	}
	version := Version{
		ID:     fmt.Sprintf("ver-%s-%02d", now.Format("20060102"), number),
		Number: number, Name: name, Note: strings.TrimSpace(req.Note),
		Actor: actorOr(req.Actor, "本地编辑者"), Status: "published",
		CreatedAt: now, PublishedAt: now,
		Rules: cloneRules(candidate.Rules), Conflicts: append([]Conflict(nil), candidate.CurrentConflicts...),
		Resolutions:        cloneResolutions(candidate.Resolutions),
		SampleValidation:   candidate.SampleValidation,
		PriorityValidation: candidate.PriorityValidation,
		Priorities:         clonePriorities(candidate.Priorities),
	}
	for i := range candidate.Versions {
		if candidate.Versions[i].Status == "published" {
			candidate.Versions[i].Status = "archived"
		}
	}
	candidate.Versions = append(candidate.Versions, version)
	candidate.PublishedVersionID = version.ID
	candidate.DraftUpdatedAt = now
	candidate.DraftUpdatedBy = version.Actor
	candidate.Audit = append(candidate.Audit, AuditEvent{
		At: now, Action: "publish", Actor: version.Actor,
		Detail: map[string]any{
			"versionId": version.ID, "version": version.Name,
			"openConflicts": 0, "samplePassed": candidate.SampleValidation.Passed,
		},
	})
	if err := s.store.Save(candidate); err != nil {
		return PublishResult{}, err
	}
	s.state = candidate
	return PublishResult{Version: version, SampleValidation: candidate.SampleValidation, PublishedAt: now}, nil
}

func openConflicts(conflicts []Conflict) []Conflict {
	out := make([]Conflict, 0)
	for _, conflict := range conflicts {
		if conflict.Status == ConflictOpen {
			out = append(out, conflict)
		}
	}
	return out
}

func (s *Service) Rollback(id string, req RollbackRequest) (RollbackResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	version, ok := versionForID(s.state.Versions, id)
	if !ok {
		return RollbackResult{}, &NotFoundError{Message: "历史版本不存在: " + id}
	}
	priorities := s.state.Priorities
	priorityValidation := ValidatePriorities(priorities)
	if !priorityValidation.Valid {
		return RollbackResult{}, &BlockedError{
			Code: "PRIORITY_VALIDATION_FAILED", Message: "优先级未通过标准库校验，不能回滚。",
			Detail: priorityValidation,
		}
	}
	candidateRules := cloneRules(version.Rules)
	versionConflicts := detectConflicts(candidateRules, priorities, version.Resolutions, s.state.Samples)
	validation := validateSamples(candidateRules, s.state.Samples, versionConflicts, priorities)
	if !validation.Passed {
		return RollbackResult{}, &BlockedError{
			Code:    "ROLLBACK_SAMPLE_VALIDATION_FAILED",
			Message: fmt.Sprintf("回滚样例集合未通过：%d/%d 个样例失败。", validation.FailedCount, validation.Total),
			Detail:  map[string]any{"sampleValidation": validation, "conflicts": versionConflicts},
		}
	}

	now := time.Now().UTC()
	candidate := cloneState(s.state)
	actor := actorOr(req.Actor, "本地编辑者")
	candidate.Rules = candidateRules
	candidate.Resolutions = cloneResolutions(version.Resolutions)
	candidate.CurrentConflicts = versionConflicts
	candidate.SampleValidation = validation
	candidate.DraftUpdatedAt = now
	candidate.DraftUpdatedBy = actor
	candidate.Audit = append(candidate.Audit, AuditEvent{
		At: now, Action: "version.rollback", Actor: actor,
		Detail: map[string]any{
			"versionId": version.ID, "version": version.Name, "reason": strings.TrimSpace(req.Reason),
			"sampleValidation": validation,
		},
	})
	if err := s.store.Save(candidate); err != nil {
		return RollbackResult{}, err
	}
	s.state = candidate
	return RollbackResult{
		VersionID: version.ID, VersionName: version.Name, AppliedAt: now,
		SampleValidation: validation, RulesApplied: len(candidateRules),
		Conflicts: versionConflicts,
	}, nil
}

func versionForID(versions []Version, id string) (Version, bool) {
	for _, version := range versions {
		if version.ID == id {
			return version, true
		}
	}
	return Version{}, false
}

type compareSide struct {
	Label      string
	Rules      []Rule
	Conflicts  []Conflict
	Priorities PriorityTable
}

func (s *Service) compareSide(id string) (compareSide, error) {
	if id == "draft" || id == "" {
		return compareSide{
			Label: "当前草稿", Rules: cloneRules(s.state.Rules),
			Conflicts:  append([]Conflict(nil), s.state.CurrentConflicts...),
			Priorities: clonePriorities(s.state.Priorities),
		}, nil
	}
	version, ok := versionForID(s.state.Versions, id)
	if !ok {
		return compareSide{}, &NotFoundError{Message: "版本不存在: " + id}
	}
	priorities := s.state.Priorities
	if len(version.Priorities) == 4 {
		priorities = version.Priorities
	}
	return compareSide{
		Label: fmt.Sprintf("%s · %s", version.Name, version.PublishedAt.Format("2006-01-02")),
		Rules: cloneRules(version.Rules), Conflicts: append([]Conflict(nil), version.Conflicts...),
		Priorities: clonePriorities(priorities),
	}, nil
}

func (s *Service) Compare(req CompareRequest) (VersionCompare, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	left, err := s.compareSide(req.LeftID)
	if err != nil {
		return VersionCompare{}, err
	}
	right, err := s.compareSide(req.RightID)
	if err != nil {
		return VersionCompare{}, err
	}
	diffs := ruleDiffs(left.Rules, right.Rules)
	added, removed, changes := conflictDiffs(left.Conflicts, right.Conflicts)
	answerDiffs := buildAnswerDiffs(s.state.Samples, left, right)
	changedAnswers := 0
	for _, diff := range answerDiffs {
		if diff.Changed {
			changedAnswers++
		}
	}
	summary := fmt.Sprintf("规则变化 %d 项；冲突新增 %d、移除 %d；样例回答变化 %d 项。",
		len(diffs), len(added), len(removed), changedAnswers)
	return VersionCompare{
		LeftID: req.LeftID, RightID: req.RightID,
		LeftLabel: left.Label, RightLabel: right.Label,
		RuleDiffs: diffs, AddedConflicts: added, RemovedConflicts: removed,
		ConflictChanges: changes, AnswerDiffs: answerDiffs, Summary: summary,
		ComparedAt: time.Now().UTC(),
	}, nil
}

func ruleDiffs(left, right []Rule) []RuleDiff {
	leftByID := make(map[string]Rule, len(left))
	rightByID := make(map[string]Rule, len(right))
	ids := make(map[string]bool)
	for _, rule := range left {
		leftByID[rule.ID] = rule
		ids[rule.ID] = true
	}
	for _, rule := range right {
		rightByID[rule.ID] = rule
		ids[rule.ID] = true
	}
	out := make([]RuleDiff, 0)
	for id := range ids {
		before, inLeft := leftByID[id]
		after, inRight := rightByID[id]
		diff := RuleDiff{RuleID: id, Scope: after.Scope, Title: after.Title}
		if !inLeft {
			diff.Scope, diff.Title, diff.Change = after.Scope, after.Title, "added"
			afterCopy := after
			diff.After = &afterCopy
		} else if !inRight {
			diff.Scope, diff.Title, diff.Change = before.Scope, before.Title, "removed"
			beforeCopy := before
			diff.Before = &beforeCopy
		} else if !rulesEqual(before, after) {
			diff.Scope, diff.Title, diff.Change = after.Scope, after.Title, "modified"
			beforeCopy, afterCopy := before, after
			diff.Before, diff.After = &beforeCopy, &afterCopy
		}
		if diff.Change != "" {
			out = append(out, diff)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		pi, pj := scopeSortRank(out[i].Scope), scopeSortRank(out[j].Scope)
		if pi != pj {
			return pi < pj
		}
		return out[i].RuleID < out[j].RuleID
	})
	return out
}

func scopeSortRank(scope string) int {
	switch scope {
	case ScopeSystem:
		return 4
	case ScopeDeveloper:
		return 3
	case ScopeUser:
		return 2
	case ScopeTool:
		return 1
	default:
		return 0
	}
}

func rulesEqual(a, b Rule) bool {
	if a.Scope != b.Scope || a.Title != b.Title || a.Text != b.Text || a.Enabled != b.Enabled {
		return false
	}
	if len(a.Tags) != len(b.Tags) {
		return false
	}
	for i := range a.Tags {
		if a.Tags[i] != b.Tags[i] {
			return false
		}
	}
	return true
}

func conflictDiffs(left, right []Conflict) ([]string, []string, []ConflictChange) {
	leftByID := make(map[string]Conflict, len(left))
	rightByID := make(map[string]Conflict, len(right))
	for _, conflict := range left {
		leftByID[conflict.ID] = conflict
	}
	for _, conflict := range right {
		rightByID[conflict.ID] = conflict
	}
	added, removed := make([]string, 0), make([]string, 0)
	changes := make([]ConflictChange, 0)
	for id, rightConflict := range rightByID {
		leftConflict, ok := leftByID[id]
		if !ok {
			added = append(added, id)
			continue
		}
		if leftConflict.Status != rightConflict.Status {
			changes = append(changes, ConflictChange{
				ID: id, Topic: rightConflict.Topic,
				BeforeStatus: leftConflict.Status, AfterStatus: rightConflict.Status,
				Change: "status",
			})
		}
	}
	for id := range leftByID {
		if _, ok := rightByID[id]; !ok {
			removed = append(removed, id)
		}
	}
	sort.Strings(added)
	sort.Strings(removed)
	sort.SliceStable(changes, func(i, j int) bool { return changes[i].ID < changes[j].ID })
	return added, removed, changes
}

func buildAnswerDiffs(samples []Sample, left, right compareSide) []AnswerDiff {
	leftViews := buildSampleViews(left.Rules, samples, left.Conflicts, left.Priorities)
	rightViews := buildSampleViews(right.Rules, samples, right.Conflicts, right.Priorities)
	leftByID := make(map[string]SampleView, len(leftViews))
	rightByID := make(map[string]SampleView, len(rightViews))
	for _, view := range leftViews {
		leftByID[view.ID] = view
	}
	for _, view := range rightViews {
		rightByID[view.ID] = view
	}
	out := make([]AnswerDiff, 0, len(samples))
	for _, sample := range samples {
		leftView := leftByID[sample.ID]
		rightView := rightByID[sample.ID]
		leftAnswer, rightAnswer := selectedAnswer(leftView), selectedAnswer(rightView)
		out = append(out, AnswerDiff{
			SampleID: sample.ID, Title: sample.Title,
			BeforeScope: leftView.PredictedScope, AfterScope: rightView.PredictedScope,
			BeforeAnswer: leftAnswer.Text, AfterAnswer: rightAnswer.Text,
			Changed: leftView.SelectedAnswerID != rightView.SelectedAnswerID,
		})
	}
	return out
}
