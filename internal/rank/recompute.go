package rank

import "time"

// AffectedKeys 计算受影响的 claim_key：规则变化影响全部，
// 来源等级变化只影响引用该来源的 claim_key。
func AffectedKeys(claims []Claim, changedSources []string, ruleChanged bool) []string {
	keys := []string{}
	seen := map[string]bool{}
	changed := map[string]bool{}
	for _, id := range changedSources {
		changed[id] = true
	}
	for _, c := range claims {
		if seen[c.Key] {
			continue
		}
		hit := ruleChanged
		if !hit {
			for _, ev := range c.Evidences {
				if changed[ev.SourceID] {
					hit = true
					break
				}
			}
		}
		if hit {
			seen[c.Key] = true
			keys = append(keys, c.Key)
		}
	}
	return keys
}

// Recompute 只重算受影响的 claim_key 分组，其余分组沿用旧结果，
// 然后重新排序并刷新规则版本与生成时间。extraKeys 用于覆盖等显式指定的键。
func Recompute(old *Result, q Query, sources []Source, claims []Claim, rules Rules,
	overrides []Override, changedSources []string, ruleChanged bool,
	extraKeys []string, now time.Time) (*Result, *RecomputeReport) {
	affected := AffectedKeys(claims, changedSources, ruleChanged)
	seen := map[string]bool{}
	for _, k := range affected {
		seen[k] = true
	}
	for _, k := range extraKeys {
		if !seen[k] {
			seen[k] = true
			affected = append(affected, k)
		}
	}
	fresh := BuildResult(q, sources, claims, rules, overrides, now)
	if old == nil {
		return fresh, &RecomputeReport{
			ChangedSources: changedSources, RuleChanged: ruleChanged,
			RuleVersion: rules.Version, AffectedClaimKeys: affected,
			RecomputedGroups: len(fresh.Groups), At: now.UTC(),
		}
	}
	freshByKey := map[string]Group{}
	for _, g := range fresh.Groups {
		freshByKey[g.ClaimKey] = g
	}
	affectedSet := map[string]bool{}
	for _, k := range affected {
		affectedSet[k] = true
	}
	merged := make([]Group, 0, len(fresh.Groups))
	used := map[string]bool{}
	for _, g := range old.Groups {
		if affectedSet[g.ClaimKey] {
			if ng, ok := freshByKey[g.ClaimKey]; ok {
				merged = append(merged, ng)
				used[g.ClaimKey] = true
			}
			continue
		}
		merged = append(merged, g)
		used[g.ClaimKey] = true
	}
	for _, g := range fresh.Groups {
		if !used[g.ClaimKey] {
			merged = append(merged, g)
		}
	}
	finalizeGroups(merged)
	fresh.Groups = merged
	conflicts, seenSrc := 0, map[string]bool{}
	ids := make([]string, 0, len(merged))
	for _, g := range merged {
		ids = append(ids, g.ID)
		if g.Conflict {
			conflicts++
		}
		for _, v := range g.Variants {
			for _, ss := range v.Sources {
				seenSrc[ss.SourceID] = true
			}
		}
	}
	fresh.ConflictCount = conflicts
	fresh.SourceCount = len(seenSrc)
	return fresh, &RecomputeReport{
		ChangedSources: changedSources, RuleChanged: ruleChanged,
		RuleVersion: rules.Version, AffectedClaimKeys: affected,
		RecomputedGroups: len(affected), At: now.UTC(),
	}
}
