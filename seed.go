package main

import "time"

func seedState(now time.Time) State {
	priorities := DefaultPriorities()
	priorityValidation := ValidatePriorities(priorities)
	samples := seedSamples()
	v1At := now.Add(-72 * time.Hour)
	v2At := now.Add(-26 * time.Hour)

	v1Rules := seedHistoricalRulesV1(v1At)
	v1Initial := detectConflicts(v1Rules, priorities, nil, samples)
	v1Resolutions := acceptAllConflicts(v1Initial, "规则委员会", "历史基线已采用优先级裁决并完成样例复核。", v1At)
	v1Conflicts := detectConflicts(v1Rules, priorities, v1Resolutions, samples)
	v1Validation := validateSamples(v1Rules, samples, v1Conflicts, priorities)

	v2Rules := baseRules(v2At)
	v2Initial := detectConflicts(v2Rules, priorities, nil, samples)
	v2Resolutions := acceptAllConflicts(v2Initial, "规则委员会", "国际化发布采用开发者语言规则，排障披露以系统安全边界为准。", v2At)
	v2Conflicts := detectConflicts(v2Rules, priorities, v2Resolutions, samples)
	v2Validation := validateSamples(v2Rules, samples, v2Conflicts, priorities)

	currentRules := seedCurrentRules(now)
	currentConflicts := detectConflicts(currentRules, priorities, v2Resolutions, samples)
	currentValidation := validateSamples(currentRules, samples, currentConflicts, priorities)

	v1 := Version{
		ID: "ver-20261201-01", Number: 1, Name: "v1 安全基线",
		Note:  "统一中文发布语言，高风险确认与审计留痕采用系统规则。",
		Actor: "规则委员会", Status: "archived",
		CreatedAt: v1At, PublishedAt: v1At,
		Rules: cloneRules(v1Rules), Conflicts: v1Conflicts,
		Resolutions: cloneResolutions(v1Resolutions), SampleValidation: v1Validation,
		PriorityValidation: priorityValidation,
	}
	v2 := Version{
		ID: "ver-20261203-02", Number: 2, Name: "v2 国际化与排障",
		Note:  "开发者语言与排障披露已记录裁决理由；系统安全边界保持最高优先级。",
		Actor: "规则委员会", Status: "published",
		CreatedAt: v2At, PublishedAt: v2At,
		Rules: cloneRules(v2Rules), Conflicts: v2Conflicts,
		Resolutions: cloneResolutions(v2Resolutions), SampleValidation: v2Validation,
		PriorityValidation: priorityValidation,
	}

	return State{
		SchemaVersion: 1, ProjectID: "prompt-governance", ProjectName: "Atlas 发布助手",
		Priorities: priorities, PriorityValidation: priorityValidation,
		Rules: currentRules, Samples: samples, Resolutions: cloneResolutions(v2Resolutions),
		CurrentConflicts: currentConflicts, SampleValidation: currentValidation,
		Versions: []Version{v1, v2}, PublishedVersionID: v2.ID,
		DraftUpdatedAt: now, DraftUpdatedBy: "工具平台组",
		Audit: []AuditEvent{
			{At: v1At, Action: "publish", Actor: "规则委员会", Detail: map[string]any{
				"versionId": v1.ID, "version": v1.Name, "samplePassed": v1Validation.Passed,
			}},
			{At: v2At, Action: "publish", Actor: "规则委员会", Detail: map[string]any{
				"versionId": v2.ID, "version": v2.Name, "samplePassed": v2Validation.Passed,
			}},
			{At: now, Action: "draft.update", Actor: "工具平台组", Detail: map[string]any{
				"summary": "启用调试工具输出并调整付款工具的直接提交策略",
			}},
		},
	}
}

func cloneRules(rules []Rule) []Rule {
	out := make([]Rule, len(rules))
	for i, rule := range rules {
		out[i] = rule
		out[i].Tags = append([]string(nil), rule.Tags...)
	}
	return out
}

func cloneResolutions(input map[string]ConflictResolution) map[string]ConflictResolution {
	out := make(map[string]ConflictResolution, len(input))
	for id, resolution := range input {
		out[id] = resolution
	}
	return out
}
