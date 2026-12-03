package rank

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"sort"
	"strconv"
	"time"
)

func shortHash(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// conflictPagePath 输出冲突结果页路径，查询参数按字典序编码。
func conflictPagePath(groupID string, q Query) string {
	vals := url.Values{}
	vals.Set("topic", q.Topic)
	vals.Set("language", q.Language)
	vals.Set("region", q.Region)
	return "/conflicts/" + groupID + "?" + vals.Encode()
}

// BuildResult 构建完整排序结果：按 claim_key 分组，组内保留所有冲突说法与来源。
func BuildResult(q Query, sources []Source, claims []Claim, rules Rules, overrides []Override, now time.Time) *Result {
	byID := make(map[string]Source, len(sources))
	for _, s := range sources {
		byID[s.ID] = s
	}
	order := []string{}
	byKey := map[string][]Claim{}
	for _, c := range claims {
		if _, ok := byKey[c.Key]; !ok {
			order = append(order, c.Key)
		}
		byKey[c.Key] = append(byKey[c.Key], c)
	}
	groups := make([]Group, 0, len(order))
	for _, key := range order {
		if g, ok := buildGroup(key, byKey[key], byID, q, rules, overrides, now); ok {
			groups = append(groups, g)
		}
	}
	finalizeGroups(groups)
	res := &Result{
		Query:       q,
		RuleVersion: rules.Version,
		GeneratedAt: now.UTC(),
		Groups:      groups,
	}
	ids := make([]string, 0, len(groups))
	seenSrc := map[string]bool{}
	for _, g := range groups {
		ids = append(ids, g.ID)
		if g.Conflict {
			res.ConflictCount++
		}
		for _, v := range g.Variants {
			for _, ss := range v.Sources {
				seenSrc[ss.SourceID] = true
			}
		}
	}
	res.SourceCount = len(seenSrc)
	res.ID = "res-" + shortHash(append([]string{q.Topic, q.Language, q.Region,
		strconv.Itoa(rules.Version)}, ids...)...)
	return res
}

// buildGroup 组装单个 claim_key 的分组；主题不适用的来源被排除。
func buildGroup(key string, claims []Claim, byID map[string]Source, q Query,
	rules Rules, overrides []Override, now time.Time) (Group, bool) {
	variants := make([]Variant, 0, len(claims))
	for _, c := range claims {
		v, ok := buildVariant(key, c, byID, q, rules, now)
		if !ok {
			continue
		}
		variants = append(variants, v)
	}
	if len(variants) == 0 {
		return Group{}, false
	}
	sort.SliceStable(variants, func(i, j int) bool {
		return variants[i].BestScore > variants[j].BestScore
	})
	applyOverrides(key, variants, overrides, now)
	id := "grp-" + shortHash("claim-key", key)
	seen := map[string]bool{}
	for _, v := range variants {
		for _, ss := range v.Sources {
			seen[ss.SourceID] = true
		}
	}
	return Group{
		ID:           id,
		ClaimKey:     key,
		BestScore:    variants[0].BestScore,
		Variants:     variants,
		Conflict:     len(variants) > 1,
		SourceCount:  len(seen),
		ConflictPage: conflictPagePath(id, q),
	}, true
}

// buildVariant 组装单条 claim 的来源列表，按有效得分降序。
func buildVariant(key string, c Claim, byID map[string]Source, q Query,
	rules Rules, now time.Time) (Variant, bool) {
	scores := make([]SourceScore, 0, len(c.Evidences))
	for _, ev := range c.Evidences {
		src, ok := byID[ev.SourceID]
		if !ok {
			continue
		}
		eval := EvaluateSource(src, q, now, rules)
		if !eval.TopicApplies || eval.Applicability <= 0 {
			continue
		}
		scores = append(scores, SourceScore{
			SourceID:       src.ID,
			SourceName:     src.Name,
			URL:            src.URL,
			AuthorityLevel: src.AuthorityLevel,
			Applicability:  Round2(eval.Applicability),
			Recency:        Round2(eval.Recency),
			Relevance:      Round2(ev.Relevance),
			EffectiveScore: EffectiveScore(src.AuthorityLevel, eval.Applicability,
				eval.Recency, ev.Relevance, rules),
			UpdatedAt:     src.UpdatedAt,
			Stale:         eval.Stale,
			MatchedScopes: eval.MatchedScopes,
		})
	}
	if len(scores) == 0 {
		return Variant{}, false
	}
	sort.SliceStable(scores, func(i, j int) bool {
		return scores[i].EffectiveScore > scores[j].EffectiveScore
	})
	return Variant{
		ID:          "var-" + shortHash("claim", key, c.Text),
		Claim:       c.Text,
		Sources:     scores,
		BestScore:   scores[0].EffectiveScore,
		SourceCount: len(scores),
	}, true
}

// applyOverrides 应用有效期内的管理员覆盖：命中的说法置顶并标记 overridden。
func applyOverrides(key string, variants []Variant, overrides []Override, now time.Time) {
	for _, o := range overrides {
		if o.ClaimKey != key || !o.Valid(now) {
			continue
		}
		for i, v := range variants {
			if v.Claim != o.Claim {
				continue
			}
			top := v
			top.Overridden = true
			if i > 0 {
				copy(variants[1:i+1], variants[0:i])
			}
			variants[0] = top
			break
		}
	}
}

// finalizeGroups 按组最高分降序排列并赋名次。
func finalizeGroups(groups []Group) {
	sort.SliceStable(groups, func(i, j int) bool {
		return groups[i].BestScore > groups[j].BestScore
	})
	for i := range groups {
		groups[i].Rank = i + 1
	}
}
