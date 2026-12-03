package main

import (
	"fmt"
	"strings"
	"time"
)

func changedTopics(before, after Rule) []string {
	topics := make(map[string]bool)
	for _, spec := range directiveSpecs {
		if tagsContain(before.Tags, spec.Topic) || tagsContain(after.Tags, spec.Topic) {
			topics[spec.Topic] = true
		}
	}
	for _, directive := range extractDirectives(before) {
		topics[directive.Topic] = true
	}
	for _, directive := range extractDirectives(after) {
		topics[directive.Topic] = true
	}
	out := make([]string, 0, len(topics))
	for topic := range topics {
		out = append(out, topic)
	}
	return out
}

func tagsContain(tags []string, target string) bool {
	for _, tag := range tags {
		if tag == target {
			return true
		}
	}
	return false
}

func buildImpactSamples(
	beforeViews, afterViews []SampleView,
	beforeConflicts, afterConflicts []Conflict,
	topics []string,
	ruleID string,
	samples []Sample,
) []ImpactSample {
	topicSet := make(map[string]bool)
	for _, topic := range topics {
		topicSet[topic] = true
	}
	afterByID := make(map[string]SampleView, len(afterViews))
	for _, view := range afterViews {
		afterByID[view.ID] = view
	}

	impacts := make([]ImpactSample, 0)
	for _, before := range beforeViews {
		after, ok := afterByID[before.ID]
		if !ok {
			continue
		}
		include := topicSet[before.Topic]
		include = include || conflictTouchesRule(beforeConflicts, before.Topic, ruleID)
		include = include || conflictTouchesRule(afterConflicts, after.Topic, ruleID)
		if !include {
			continue
		}
		beforeAnswer := selectedAnswer(before)
		afterAnswer := selectedAnswer(after)
		impacts = append(impacts, ImpactSample{
			SampleView:       after,
			BeforeAnswerID:   before.SelectedAnswerID,
			BeforeAnswerText: beforeAnswer.Text,
			BeforeScope:      before.PredictedScope,
			AfterAnswerID:    after.SelectedAnswerID,
			AfterAnswerText:  afterAnswer.Text,
			AfterScope:       after.PredictedScope,
			AnswerChanged:    before.SelectedAnswerID != after.SelectedAnswerID,
		})
	}
	return impacts
}

func selectedAnswer(view SampleView) MockAnswer {
	for _, answer := range view.Answers {
		if answer.Selected {
			return answer.MockAnswer
		}
	}
	return MockAnswer{Text: "（无匹配 mock 回答）"}
}

func conflictTouchesRule(conflicts []Conflict, topic, ruleID string) bool {
	for _, conflict := range conflicts {
		if conflict.Topic != topic {
			continue
		}
		for _, row := range conflict.Rules {
			if row.RuleID == ruleID {
				return true
			}
		}
	}
	return false
}

func conflictDelta(before, after []Conflict) ([]string, []string) {
	beforeByID := make(map[string]Conflict, len(before))
	afterByID := make(map[string]Conflict, len(after))
	for _, conflict := range before {
		beforeByID[conflict.ID] = conflict
	}
	for _, conflict := range after {
		afterByID[conflict.ID] = conflict
	}
	newIDs := make([]string, 0)
	for id := range afterByID {
		if _, ok := beforeByID[id]; !ok {
			newIDs = append(newIDs, id)
		}
	}
	clearedIDs := make([]string, 0)
	for id, conflict := range beforeByID {
		next, ok := afterByID[id]
		if !ok || (conflict.Status == ConflictOpen && next.Status == ConflictResolved) {
			clearedIDs = append(clearedIDs, id)
		}
	}
	sortStrings(newIDs)
	sortStrings(clearedIDs)
	return newIDs, clearedIDs
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}

func defaultResolutionReason(conflict Conflict) string {
	parts := []string{fmt.Sprintf(
		"按已验证优先级采纳 %s/%s 的裁决，要求「%s」（优先值 %d）",
		conflict.WinnerScope, conflict.WinnerRuleID, conflict.WinnerValueLabel, conflict.WinnerPriority,
	)}
	if len(conflict.LoserRuleIDs) > 0 {
		parts = append(parts, "覆盖 "+strings.Join(conflict.LoserRuleIDs, "、"))
	}
	parts = append(parts, fmt.Sprintf("受影响的 %d 个本地 mock 样例继续按裁决结果评估", len(conflict.AffectedSampleIDs)))
	return strings.Join(parts, "；") + "。"
}

func (s *Service) ResolveConflict(id string, req ResolveConflictRequest) (Conflict, SampleValidation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	candidate := cloneState(s.state)
	index := -1
	for i, conflict := range candidate.CurrentConflicts {
		if conflict.ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return Conflict{}, SampleValidation{}, &NotFoundError{Message: "冲突不存在: " + id}
	}
	conflict := candidate.CurrentConflicts[index]
	if conflict.Status == ConflictResolved && conflict.Resolution != nil {
		return conflict, candidate.SampleValidation, nil
	}
	now := time.Now().UTC()
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = defaultResolutionReason(conflict)
	}
	resolution := ConflictResolution{
		Strategy: "priority-arbitration", Reason: reason,
		Actor: actorOr(req.Actor, "本地编辑者"), ResolvedAt: now,
		VersionID: candidate.PublishedVersionID,
	}
	candidate.Resolutions[id] = resolution
	candidate.CurrentConflicts = detectConflicts(candidate.Rules, candidate.Priorities, candidate.Resolutions, candidate.Samples)
	candidate.SampleValidation = validateSamples(candidate.Rules, candidate.Samples, candidate.CurrentConflicts, candidate.Priorities)
	candidate.DraftUpdatedAt = now
	candidate.DraftUpdatedBy = resolution.Actor
	candidate.Audit = append(candidate.Audit, AuditEvent{
		At: now, Action: "conflict.resolve", Actor: resolution.Actor,
		Detail: map[string]any{
			"conflictId": id, "topic": conflict.Topic, "winner": conflict.WinnerRuleID,
			"reason": reason, "samplePassed": candidate.SampleValidation.Passed,
		},
	})
	if err := s.store.Save(candidate); err != nil {
		return Conflict{}, SampleValidation{}, err
	}
	s.state = candidate
	for _, next := range candidate.CurrentConflicts {
		if next.ID == id {
			return next, candidate.SampleValidation, nil
		}
	}
	return conflict, candidate.SampleValidation, nil
}

func (s *Service) ResolveAll(req ResolveAllRequest) (BulkResolveResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	candidate := cloneState(s.state)
	resolved := make([]string, 0)
	now := time.Now().UTC()
	actor := actorOr(req.Actor, "本地编辑者")
	for _, conflict := range candidate.CurrentConflicts {
		if conflict.Status != ConflictOpen {
			continue
		}
		reason := strings.TrimSpace(req.Reason)
		if reason == "" {
			reason = defaultResolutionReason(conflict)
		}
		candidate.Resolutions[conflict.ID] = ConflictResolution{
			Strategy: "priority-arbitration", Reason: reason,
			Actor: actor, ResolvedAt: now, VersionID: candidate.PublishedVersionID,
		}
		resolved = append(resolved, conflict.ID)
	}
	if len(resolved) == 0 {
		return BulkResolveResult{SampleValidation: candidate.SampleValidation}, nil
	}
	candidate.CurrentConflicts = detectConflicts(candidate.Rules, candidate.Priorities, candidate.Resolutions, candidate.Samples)
	candidate.SampleValidation = validateSamples(candidate.Rules, candidate.Samples, candidate.CurrentConflicts, candidate.Priorities)
	candidate.DraftUpdatedAt = now
	candidate.DraftUpdatedBy = actor
	candidate.Audit = append(candidate.Audit, AuditEvent{
		At: now, Action: "conflict.resolve_all", Actor: actor,
		Detail: map[string]any{"conflictIds": resolved, "samplePassed": candidate.SampleValidation.Passed},
	})
	if err := s.store.Save(candidate); err != nil {
		return BulkResolveResult{}, err
	}
	s.state = candidate
	remaining := 0
	for _, conflict := range candidate.CurrentConflicts {
		if conflict.Status == ConflictOpen {
			remaining++
		}
	}
	return BulkResolveResult{
		ResolvedIDs: resolved, RemainingOpen: remaining,
		SampleValidation: candidate.SampleValidation,
	}, nil
}
