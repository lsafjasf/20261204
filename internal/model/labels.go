package model

import "strings"

// UseLabel returns the Chinese display label for a usage purpose.
func UseLabel(u Use) string {
	switch u {
	case UseResearch:
		return "研究"
	case UseEducation:
		return "教学"
	case UseCitation:
		return "引用署名"
	case UseInternal:
		return "内部使用"
	case UseCommercial:
		return "商业用途"
	case UseRedistribution:
		return "再分发"
	case UseModification:
		return "修改衍生"
	case UsePublicWeb:
		return "公开发布"
	case UseAITraining:
		return "AI 训练"
	default:
		return string(u)
	}
}

// UseLabels renders a usage set as Chinese labels joined by "、".
func UseLabels(uses []Use) string {
	parts := make([]string, 0, len(uses))
	for _, u := range uses {
		parts = append(parts, UseLabel(u))
	}
	return strings.Join(parts, "、")
}

// ViolationLabel returns the Chinese label for a violation kind.
func ViolationLabel(k ViolationKind) string {
	switch k {
	case ViolationUse:
		return "用途不被允许"
	case ViolationRegion:
		return "地区限制冲突"
	case ViolationExpired:
		return "许可已过期"
	case ViolationNotEffective:
		return "许可尚未生效"
	case ViolationWindowBad:
		return "有效期数据异常"
	case ViolationPageMissing:
		return "许可证页读取失败"
	default:
		return string(k)
	}
}

// ConflictStatusLabel returns the Chinese label for a conflict status.
func ConflictStatusLabel(s ConflictStatus) string {
	switch s {
	case ConflictOpen:
		return "存在冲突"
	case ConflictResolved:
		return "已解决"
	case ConflictBlocked:
		return "不可使用"
	case ConflictClosed:
		return "已关闭"
	default:
		return string(s)
	}
}

// ProcessingLabel returns the Chinese label for a processing state.
func ProcessingLabel(p ProcessingStatus) string {
	switch p {
	case ProcPending:
		return "待处理"
	case ProcMockSuggested:
		return "已获取替换建议"
	case ProcReplaced:
		return "已应用替换"
	case ProcUnusable:
		return "判定不可用"
	case ProcClosed:
		return "已归档关闭"
	default:
		return string(p)
	}
}

// NormalizeRegion uppercases and trims a region code.
func NormalizeRegion(region string) string {
	return strings.ToUpper(strings.TrimSpace(region))
}

// RegionMatches reports whether requested region is covered by one allowed
// code. Wildcards and the EU/EEA bloc equivalence are supported.
func RegionMatches(requested, allowed string) bool {
	r := NormalizeRegion(requested)
	a := NormalizeRegion(allowed)
	if r == "" || a == "" {
		return false
	}
	if RegionWildcards[a] || a == r {
		return true
	}
	if bloc, ok := RegionBlocs[r]; ok {
		return RegionBlocs[a] == bloc
	}
	if bloc, ok := RegionBlocs[a]; ok {
		return RegionBlocs[r] == bloc
	}
	return false
}

// RegionAllowed reports whether requested region satisfies the license region
// scope: denied list wins, then the allowed list (empty means global).
func RegionAllowed(region string, allowed, denied []string) (bool, string) {
	r := NormalizeRegion(region)
	for _, d := range denied {
		if RegionMatches(r, d) {
			return false, "地区 " + r + " 在许可证明确禁止名单（" + strings.Join(denied, "/") + "）中"
		}
	}
	if len(allowed) == 0 {
		return true, ""
	}
	for _, a := range allowed {
		if RegionMatches(r, a) {
			return true, ""
		}
	}
	return false, "地区 " + r + " 不在允许范围（" + strings.Join(allowed, "/") + "）内"
}

// UseAllowed reports whether every intended use is granted.
func UseAllowed(intended []Use, granted []Use) (missing []Use) {
	grant := make(map[Use]bool, len(granted))
	for _, u := range granted {
		grant[u] = true
	}
	for _, u := range intended {
		if !grant[u] {
			missing = append(missing, u)
		}
	}
	return missing
}
