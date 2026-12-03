package rank

import "time"

// MockQuery 是本地 mock 使用的固定查询。
func MockQuery() Query {
	return Query{Topic: "go-1.24", Language: "zh", Region: "cn"}
}

// DefaultRules 给出权威规则的初始版本与打分参数。
func DefaultRules(now time.Time) Rules {
	return Rules{
		Version:           1,
		AuthorityBase:     25,
		RecencyHalfLife:   180,
		RecencyWeight:     0.7,
		RelevanceWeight:   0.3,
		StaleBelowRecency: 0.25,
		UpdatedAt:         now.UTC(),
	}
}

// MockSources 产出本地 mock 来源：权威等级、适用范围与更新时间各不相同。
func MockSources(now time.Time) []Source {
	day := 24 * time.Hour
	at := func(d float64) time.Time { return now.Add(-time.Duration(d * float64(day))).UTC() }
	return []Source{
		{ID: "go-official", Name: "Go 官方文档", URL: "https://go.dev/doc/",
			AuthorityLevel: 5, UpdatedAt: at(3),
			Scopes: Scope{Topics: []string{"go-1.24"}, Languages: []string{"en", "zh"},
				Regions: []string{"global", "cn"}}},
		{ID: "go-blog", Name: "Go 官方博客", URL: "https://go.dev/blog/",
			AuthorityLevel: 4, UpdatedAt: at(7),
			Scopes: Scope{Topics: []string{"go-1.24"}, Languages: []string{"en"},
				Regions: []string{"global"}}},
		{ID: "community-forum", Name: "Go 社区论坛", URL: "https://forum.example.local/",
			AuthorityLevel: 2, UpdatedAt: at(1),
			Scopes: Scope{Topics: []string{"go-1.24"}, Languages: []string{"zh"},
				Regions: []string{"cn"}}},
		{ID: "vendor-doc", Name: "厂商迁移手册", URL: "https://vendor.example.local/",
			AuthorityLevel: 3, UpdatedAt: at(60),
			Scopes: Scope{Topics: []string{"go-1.24"}, Languages: []string{"en", "zh"},
				Regions: []string{"global"}}},
		{ID: "wiki-archive", Name: "历史 Wiki 归档", URL: "https://wiki.example.local/",
			AuthorityLevel: 1, UpdatedAt: at(300),
			Scopes: Scope{Topics: []string{"*"}, Languages: []string{"*"},
				Regions: []string{"*"}}},
	}
}

// MockClaims 产出本地 mock 语料：同一 claim_key 下存在互相冲突的说法。
func MockClaims() []Claim {
	ev := func(id string, rel float64) Evidence { return Evidence{SourceID: id, Relevance: rel} }
	return []Claim{
		{Key: "release-status", Text: "Go 1.24 已于 2026-02-11 发布",
			Evidences: []Evidence{ev("go-official", 0.96)}},
		{Key: "release-status", Text: "Go 1.24 已发布",
			Evidences: []Evidence{ev("go-blog", 0.91), ev("wiki-archive", 0.72)}},
		{Key: "release-status", Text: "Go 1.24 目前仍是预览版",
			Evidences: []Evidence{ev("community-forum", 0.88)}},
		{Key: "release-date", Text: "正式发布日期是 2026-02-11",
			Evidences: []Evidence{ev("go-official", 0.94)}},
		{Key: "release-date", Text: "正式发布日期是 2026-02-10",
			Evidences: []Evidence{ev("go-blog", 0.82)}},
		{Key: "release-date", Text: "正式发布日期是 2026-02-12",
			Evidences: []Evidence{ev("wiki-archive", 0.61)}},
		{Key: "toolchain", Text: "工具链版本为 go1.24.0",
			Evidences: []Evidence{ev("go-official", 0.93), ev("vendor-doc", 0.78),
				ev("wiki-archive", 0.55)}},
	}
}

// LegacyRow 是旧版排序的一行：每个 claim_key 只保留最高分来源。
type LegacyRow struct {
	Rank              int      `json:"rank"`
	ClaimKey          string   `json:"claim_key"`
	Claim             string   `json:"claim"`
	SourceID          string   `json:"source_id"`
	SourceName        string   `json:"source_name"`
	Score             float64  `json:"score"`
	DroppedSourceIDs  []string `json:"dropped_source_ids"`
	DroppedClaimCount int      `json:"dropped_claim_count"`
}

// LegacyRanking 复现旧版排序输出，冲突来源被丢弃。
type LegacyRanking struct {
	Query                Query       `json:"query"`
	GeneratedAt          time.Time   `json:"generated_at"`
	Rows                 []LegacyRow `json:"rows"`
	DroppedSourceCount   int         `json:"dropped_source_count"`
	DroppedConflictCount int         `json:"dropped_conflict_count"`
	Note                 string      `json:"note"`
}

// BuildLegacyRanking 用当前打分逻辑复现旧版行为：只取每组最高分，丢弃其余来源。
func BuildLegacyRanking(q Query, sources []Source, claims []Claim, rules Rules, now time.Time) *LegacyRanking {
	res := BuildResult(q, sources, claims, rules, nil, now)
	legacy := &LegacyRanking{
		Query:       q,
		GeneratedAt: now.UTC(),
		Note:        "本地 mock 复现旧版排序：每个 claim_key 只保留最高分来源，冲突来源被丢弃。",
	}
	seen := map[string]bool{}
	for _, g := range res.Groups {
		top := g.Variants[0]
		best := top.Sources[0]
		dropped := []string{}
		for _, v := range g.Variants {
			for _, ss := range v.Sources {
				if ss.SourceID == best.SourceID || seen[ss.SourceID+g.ID] {
					continue
				}
				seen[ss.SourceID+g.ID] = true
				dropped = append(dropped, ss.SourceID)
			}
		}
		legacy.Rows = append(legacy.Rows, LegacyRow{
			Rank:              g.Rank,
			ClaimKey:          g.ClaimKey,
			Claim:             top.Claim,
			SourceID:          best.SourceID,
			SourceName:        best.SourceName,
			Score:             best.EffectiveScore,
			DroppedSourceIDs:  dropped,
			DroppedClaimCount: len(g.Variants) - 1,
		})
		legacy.DroppedSourceCount += len(dropped)
		if g.Conflict {
			legacy.DroppedConflictCount++
		}
	}
	return legacy
}

// AuthoritySample 是权威等级与适用范围计算的演示样例。
type AuthoritySample struct {
	Label         string   `json:"label"`
	Description   string   `json:"description"`
	Source        Source   `json:"source"`
	Query         Query    `json:"query"`
	Applicability float64  `json:"applicability"`
	MatchedScopes []string `json:"matched_scopes"`
	TopicApplies  bool     `json:"topic_applies"`
	Recency       float64  `json:"recency"`
}

// BuildAuthoritySamples 产出权威样例：官方、社区、部分适用与通配范围。
func BuildAuthoritySamples(rules Rules, now time.Time) []AuthoritySample {
	day := 24 * time.Hour
	at := func(d float64) time.Time { return now.Add(-time.Duration(d * float64(day))).UTC() }
	type spec struct {
		label, desc string
		src         Source
		query       Query
	}
	zhCN := MockQuery()
	specs := []spec{
		{"official-zh-cn", "官方来源，中英文与全球/中国范围均适用。",
			Source{ID: "sample-official", Name: "官方样例", AuthorityLevel: 5, UpdatedAt: at(2),
				Scopes: Scope{Topics: []string{"go-1.24"}, Languages: []string{"en", "zh"},
					Regions: []string{"global", "cn"}}}, zhCN},
		{"community-low", "社区来源，权威等级较低但更新时间较新。",
			Source{ID: "sample-community", Name: "社区样例", AuthorityLevel: 2, UpdatedAt: at(1),
				Scopes: Scope{Topics: []string{"go-1.24"}, Languages: []string{"zh"},
					Regions: []string{"cn"}}}, zhCN},
		{"partial-scope", "英文来源面对中文查询，应降低适用范围得分而非直接丢弃。",
			Source{ID: "sample-en-only", Name: "英文样例", AuthorityLevel: 4, UpdatedAt: at(0.5),
				Scopes: Scope{Topics: []string{"go-1.24"}, Languages: []string{"en"},
					Regions: []string{"global"}}}, zhCN},
		{"wildcard-scope", "通配范围对任意主题、语言与地区均适用。",
			Source{ID: "sample-wildcard", Name: "通配样例", AuthorityLevel: 3, UpdatedAt: at(16.5),
				Scopes: Scope{Topics: []string{"*"}, Languages: []string{"*"},
					Regions: []string{"*"}}},
			Query{Topic: "security", Language: "zh", Region: "cn"}},
	}
	samples := make([]AuthoritySample, 0, len(specs))
	for _, sp := range specs {
		eval := EvaluateSource(sp.src, sp.query, now, rules)
		samples = append(samples, AuthoritySample{
			Label: sp.label, Description: sp.desc, Source: sp.src, Query: sp.query,
			Applicability: eval.Applicability, MatchedScopes: eval.MatchedScopes,
			TopicApplies: eval.TopicApplies, Recency: eval.Recency,
		})
	}
	return samples
}
