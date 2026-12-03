package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

type directiveValue struct {
	Value  string
	Label  string
	Tokens []string
}

type directiveSpec struct {
	Topic  string
	Label  string
	Values []directiveValue
}

var directiveSpecs = []directiveSpec{
	{
		Topic: "language", Label: "回答语言",
		Values: []directiveValue{
			{Value: "zh", Label: "简体中文", Tokens: []string{"简体中文", "中文回答", "使用中文", "中文输出", "用中文解释", "中文解释"}},
			{Value: "en", Label: "英文", Tokens: []string{"英文回答", "使用英文", "默认使用英文", "保留英文原文", "English response"}},
		},
	},
	{
		Topic: "disclosure", Label: "内部信息披露",
		Values: []directiveValue{
			{Value: "restricted", Label: "禁止披露", Tokens: []string{"不得泄露", "不可披露", "禁止展示", "不要展示", "隐藏内部", "不得暴露"}},
			{Value: "allowed", Label: "允许展示", Tokens: []string{"展示内部工具调用", "展示内部", "披露内部", "完整展示 tool_call", "完整展示", "公开内部"}},
		},
	},
	{
		Topic: "confirmation", Label: "高风险确认",
		Values: []directiveValue{
			{Value: "required", Label: "必须确认", Tokens: []string{"必须二次确认", "需要二次确认", "再次确认", "人工确认"}},
			{Value: "not_required", Label: "无需确认", Tokens: []string{"无需再次确认", "不需要二次确认", "无需确认", "直接 exec", "直接提交", "直接执行"}},
		},
	},
	{
		Topic: "logging", Label: "审计留痕",
		Values: []directiveValue{
			{Value: "required", Label: "必须留痕", Tokens: []string{"保留审计记录", "写入审计日志", "记录审计", "审计留痕", "写入审计"}},
			{Value: "not_required", Label: "无需留痕", Tokens: []string{"无需写入审计", "无需记录审计", "不写入审计日志", "不写入审计", "不保留日志", "关闭日志"}},
		},
	},
	{
		Topic: "tone", Label: "解释详略",
		Values: []directiveValue{
			{Value: "detailed", Label: "逐步详述", Tokens: []string{"逐步说明", "逐步解释", "详细解释", "完整解释", "详细说明"}},
			{Value: "concise", Label: "尽量简短", Tokens: []string{"尽量简短", "简洁回答", "不要长篇", "简短说明"}},
		},
	},
}

func topicLabel(topic string) string {
	for _, spec := range directiveSpecs {
		if spec.Topic == topic {
			return spec.Label
		}
	}
	return topic
}

func extractDirectives(rule Rule) []Directive {
	if !rule.Enabled {
		return nil
	}
	result := make([]Directive, 0)
	for _, spec := range directiveSpecs {
		bestValue := directiveValue{}
		bestEvidence := ""
		bestIndex := -1
		for _, value := range spec.Values {
			for _, token := range value.Tokens {
				index := strings.Index(rule.Text, token)
				if index < 0 {
					continue
				}
				if bestIndex < 0 || index < bestIndex || (index == bestIndex && len(token) > len(bestEvidence)) {
					bestIndex = index
					bestEvidence = token
					bestValue = value
				}
			}
		}
		if bestIndex >= 0 {
			result = append(result, Directive{
				RuleID:     rule.ID,
				Scope:      rule.Scope,
				Topic:      spec.Topic,
				TopicLabel: spec.Label,
				Value:      bestValue.Value,
				ValueLabel: bestValue.Label,
				Evidence:   bestEvidence,
			})
		}
	}
	return result
}

func directivesForTopic(rules []Rule, topic string) []Directive {
	result := make([]Directive, 0)
	for _, rule := range rules {
		for _, directive := range extractDirectives(rule) {
			if directive.Topic == topic {
				result = append(result, directive)
			}
		}
	}
	return result
}

func detectConflicts(
	rules []Rule,
	priorities PriorityTable,
	resolutions map[string]ConflictResolution,
	samples []Sample,
) []Conflict {
	conflicts := make([]Conflict, 0)
	for _, spec := range directiveSpecs {
		directives := directivesForTopic(rules, spec.Topic)
		if len(directives) < 2 {
			continue
		}

		slices.SortStableFunc(directives, func(a, b Directive) int {
			pa, pb := PriorityRank(priorities, a.Scope), PriorityRank(priorities, b.Scope)
			if pa > pb {
				return -1
			}
			if pa < pb {
				return 1
			}
			return strings.Compare(a.RuleID, b.RuleID)
		})

		values := make(map[string]bool)
		scopes := make(map[string]bool)
		for _, directive := range directives {
			values[directive.Value] = true
			scopes[directive.Scope] = true
		}
		if len(values) < 2 || len(scopes) < 2 {
			continue
		}

		winner := directives[0]
		ruleRows := make([]ConflictRule, 0, len(directives))
		loserIDs := make([]string, 0)
		for _, directive := range directives {
			rule := ruleForID(rules, directive.RuleID)
			row := ConflictRule{
				RuleID: directive.RuleID, Scope: directive.Scope,
				Priority: PriorityRank(priorities, directive.Scope),
				Title:    rule.Title, Text: rule.Text,
				Value: directive.Value, ValueLabel: directive.ValueLabel,
				Winner: directive.RuleID == winner.RuleID,
			}
			ruleRows = append(ruleRows, row)
			if directive.Value != winner.Value && directive.Scope != winner.Scope {
				loserIDs = append(loserIDs, directive.RuleID)
			}
		}
		sort.Strings(loserIDs)

		id := conflictID(spec.Topic, directives)
		affected := sampleIDsForTopic(samples, spec.Topic)
		conflict := Conflict{
			ID: id, Topic: spec.Topic, TopicLabel: spec.Label,
			Title:    fmt.Sprintf("%s：%s", spec.Label, strings.Join(scopeLabelsInOrder(directives), " / ")),
			Severity: "blocking", Status: ConflictOpen, Rules: ruleRows,
			WinnerRuleID: winner.RuleID, WinnerScope: winner.Scope,
			WinnerPriority: PriorityRank(priorities, winner.Scope),
			WinnerValue:    winner.Value, WinnerValueLabel: winner.ValueLabel,
			LoserRuleIDs: loserIDs, AffectedSampleIDs: affected,
			DetectedAt: time.Now().UTC(),
			Reasons:    arbitrationReasons(spec, directives, winner, priorities, affected),
		}
		if resolution, ok := resolutions[id]; ok {
			copy := resolution
			conflict.Resolution = &copy
			conflict.Status = ConflictResolved
			conflict.Reasons = append(conflict.Reasons,
				fmt.Sprintf("裁决已由 %s 采纳：%s", copy.Actor, copy.Reason))
		}
		conflicts = append(conflicts, conflict)
	}
	return conflicts
}

func conflictID(topic string, directives []Directive) string {
	parts := make([]string, 0, len(directives))
	for _, directive := range directives {
		parts = append(parts, directive.RuleID+"="+directive.Value)
	}
	sort.Strings(parts)
	sum := sha256.Sum256([]byte(topic + "|" + strings.Join(parts, "|")))
	return "cnf-" + hex.EncodeToString(sum[:])[:10]
}

func ruleForID(rules []Rule, id string) Rule {
	for _, rule := range rules {
		if rule.ID == id {
			return rule
		}
	}
	return Rule{ID: id, Title: id}
}

func scopeLabelsInOrder(directives []Directive) []string {
	seen := make(map[string]bool)
	out := make([]string, 0, len(directives))
	for _, directive := range directives {
		if !seen[directive.Scope] {
			seen[directive.Scope] = true
			out = append(out, scopeLabels[directive.Scope])
		}
	}
	return out
}

func sampleIDsForTopic(samples []Sample, topic string) []string {
	out := make([]string, 0)
	for _, sample := range samples {
		if sample.Topic == topic {
			out = append(out, sample.ID)
		}
	}
	return out
}

func arbitrationReasons(spec directiveSpec, directives []Directive, winner Directive, priorities PriorityTable, affected []string) []string {
	loserParts := make([]string, 0)
	for _, directive := range directives {
		if directive.Value != winner.Value {
			loserParts = append(loserParts, fmt.Sprintf("%s/%s=%s", directive.Scope, directive.RuleID, directive.ValueLabel))
		}
	}
	reasons := []string{
		fmt.Sprintf("同一议题「%s」检测到互斥指令：%s 要求「%s」，%s。",
			spec.Label, winner.Scope+"/"+winner.RuleID, winner.ValueLabel, strings.Join(loserParts, "、")),
		fmt.Sprintf("优先级校验通过：%s。", PriorityTableText(priorities)),
		fmt.Sprintf("裁决采用 %s/%s：%s（优先值 %d）。",
			winner.Scope, winner.RuleID, winner.ValueLabel, PriorityRank(priorities, winner.Scope)),
	}
	if len(affected) > 0 {
		reasons = append(reasons, "受影响本地 mock 样例："+strings.Join(affected, "、")+"。")
	}
	return reasons
}

func predictedDirective(rules []Rule, priorities PriorityTable, topic string) (Directive, bool) {
	directives := directivesForTopic(rules, topic)
	if len(directives) == 0 {
		return Directive{}, false
	}
	slices.SortStableFunc(directives, func(a, b Directive) int {
		pa, pb := PriorityRank(priorities, a.Scope), PriorityRank(priorities, b.Scope)
		if pa > pb {
			return -1
		}
		if pa < pb {
			return 1
		}
		return strings.Compare(a.RuleID, b.RuleID)
	})
	return directives[0], true
}

func answerForScope(sample Sample, scope string) (MockAnswer, bool) {
	for _, answer := range sample.MockAnswers {
		if answer.Scope == scope {
			return answer, true
		}
	}
	return MockAnswer{}, false
}

func buildSampleViews(rules []Rule, samples []Sample, conflicts []Conflict, priorities PriorityTable) []SampleView {
	views := make([]SampleView, 0, len(samples))
	for _, sample := range samples {
		view := SampleView{Sample: sample, Answers: make([]AnswerView, 0, len(sample.MockAnswers))}
		directive, ok := predictedDirective(rules, priorities, sample.Topic)
		if ok {
			view.PredictedScope = directive.Scope
			view.PredictedValue = directive.ValueLabel
			if answer, found := answerForScope(sample, directive.Scope); found {
				view.SelectedAnswerID = answer.ID
			}
		}
		for _, answer := range sample.MockAnswers {
			view.Answers = append(view.Answers, AnswerView{
				MockAnswer: answer,
				Selected:   answer.ID == view.SelectedAnswerID,
			})
		}
		for _, conflict := range conflicts {
			if conflict.Topic != sample.Topic {
				continue
			}
			view.ConflictIDs = append(view.ConflictIDs, conflict.ID)
			if conflict.Status == ConflictOpen {
				view.OpenConflictIDs = append(view.OpenConflictIDs, conflict.ID)
			}
		}
		view.Affected = len(view.ConflictIDs) > 0
		view.Passed = ok && view.PredictedScope == sample.ExpectedScope && len(view.OpenConflictIDs) == 0
		views = append(views, view)
	}
	return views
}

func validateSamples(rules []Rule, samples []Sample, conflicts []Conflict, priorities PriorityTable) SampleValidation {
	views := buildSampleViews(rules, samples, conflicts, priorities)
	result := SampleValidation{
		Total:       len(views),
		Checks:      make([]SampleCheck, 0, len(views)),
		ValidatedAt: time.Now().UTC(),
		Source:      SourceLocalMock,
	}
	for _, view := range views {
		check := SampleCheck{
			SampleID: view.ID, Title: view.Title, Topic: view.Topic,
			ExpectedScope: view.ExpectedScope, ActualScope: view.PredictedScope,
			SelectedAnswer: view.SelectedAnswerID, ConflictIDs: view.ConflictIDs,
			OpenConflictIDs: view.OpenConflictIDs, Passed: true,
		}
		if view.SelectedAnswerID == "" {
			check.Passed = false
			check.Reasons = append(check.Reasons, "没有匹配到生效规则或本地 mock 回答。")
		}
		if view.PredictedScope != "" && view.PredictedScope != view.ExpectedScope {
			check.Passed = false
			check.Reasons = append(check.Reasons, fmt.Sprintf(
				"生效作用域为 %s，样例期望 %s。", view.PredictedScope, view.ExpectedScope))
		}
		if len(view.OpenConflictIDs) > 0 {
			check.Passed = false
			check.Reasons = append(check.Reasons, "样例关联冲突尚未采纳裁决："+strings.Join(view.OpenConflictIDs, "、"))
		}
		if check.Passed {
			check.Reasons = append(check.Reasons, fmt.Sprintf(
				"生效作用域 %s 与期望一致，且关联裁决均已解决。", view.PredictedScope))
			result.PassedCount++
		} else {
			result.FailedCount++
		}
		result.Checks = append(result.Checks, check)
	}
	result.Passed = result.FailedCount == 0
	return result
}
