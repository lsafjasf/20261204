package main

import (
	"fmt"
	"slices"
	"sort"
	"time"
)

const priorityStandard = "Go 1.24 标准库（slices / sort / maps）"

var requiredPriority = map[string]int{
	ScopeSystem:    4,
	ScopeDeveloper: 3,
	ScopeUser:      2,
	ScopeTool:      1,
}

var scopeLabels = map[string]string{
	ScopeSystem:    "系统指令",
	ScopeDeveloper: "开发者指令",
	ScopeUser:      "用户指令",
	ScopeTool:      "工具指令",
}

// ValidatePriorities checks the full precedence contract. The caller does not
// trust rule-local numbers: only this validated table can drive arbitration.
func ValidatePriorities(table PriorityTable) PriorityValidation {
	now := time.Now().UTC()
	out := PriorityValidation{Standard: priorityStandard, CheckedAt: now}

	scopes := make([]string, 0, len(table))
	for scope := range table {
		scopes = append(scopes, scope)
	}
	sort.Strings(scopes)
	expectedScopes := []string{ScopeDeveloper, ScopeSystem, ScopeTool, ScopeUser}

	checks := make([]PriorityCheck, 0, 4)
	checks = append(checks, PriorityCheck{
		Name:   "四类指令齐全",
		Passed: slices.Equal(scopes, expectedScopes),
		Detail: fmt.Sprintf("实际作用域：%v；要求：system / developer / user / tool 四类齐全且无未知项", scopes),
	})

	exact := true
	for _, scope := range expectedScopes {
		if table[scope] != requiredPriority[scope] {
			exact = false
		}
	}
	checks = append(checks, PriorityCheck{
		Name:   "优先级常量一致",
		Passed: exact,
		Detail: "system=4 > developer=3 > user=2 > tool=1",
	})

	seen := make(map[int]string, len(table))
	unique := true
	for _, scope := range scopes {
		priority := table[scope]
		if other, ok := seen[priority]; ok {
			unique = false
			_ = other
		}
		seen[priority] = scope
	}
	checks = append(checks, PriorityCheck{
		Name:   "优先级值唯一",
		Passed: unique,
		Detail: "每个指令层必须拥有互不相同的数值，避免平局裁决",
	})

	precedenceOrder := []string{ScopeSystem, ScopeDeveloper, ScopeUser, ScopeTool}
	validOrder := len(table) == 4
	for i := 0; i+1 < len(precedenceOrder); i++ {
		if table[precedenceOrder[i]] <= table[precedenceOrder[i+1]] {
			validOrder = false
		}
	}
	checks = append(checks, PriorityCheck{
		Name:   "严格降序可裁决",
		Passed: validOrder,
		Detail: "按 sort/slices 降序比较后必须得到 4 > 3 > 2 > 1",
	})

	out.Checks = checks
	out.Valid = true
	for _, check := range checks {
		if !check.Passed {
			out.Valid = false
		}
	}
	out.Order = PriorityChain(table)
	return out
}

func PriorityChain(table PriorityTable) []string {
	scopes := make([]string, 0, len(table))
	for scope := range table {
		scopes = append(scopes, scope)
	}
	slices.SortStableFunc(scopes, func(a, b string) int {
		if table[a] > table[b] {
			return -1
		}
		if table[a] < table[b] {
			return 1
		}
		return 0
	})
	return scopes
}

func PriorityRank(table PriorityTable, scope string) int {
	return table[scope]
}

func PriorityTableText(table PriorityTable) string {
	parts := make([]string, 0, len(table))
	for _, scope := range PriorityChain(table) {
		parts = append(parts, fmt.Sprintf("%s(%d)", scope, table[scope]))
	}
	return joinWith(parts, " > ")
}

func joinWith(values []string, separator string) string {
	if len(values) == 0 {
		return ""
	}
	out := values[0]
	for _, value := range values[1:] {
		out += separator + value
	}
	return out
}
