package discovery

import (
	"sort"
	"strings"

	"tool-discovery/internal/registry"
)

type Candidate struct {
	Tool           registry.Tool `json:"tool"`
	MatchedOn      []string      `json:"matchedOn"`
	KeywordHits    []string      `json:"keywordHits"`
	Score          int           `json:"score"`
	BlockedReasons []string      `json:"blockedReasons,omitempty"`
	Fingerprint    string        `json:"fingerprint"`
}

type ConflictGroup struct {
	Capability string      `json:"capability"`
	Candidates []Candidate `json:"candidates"`
}

type Report struct {
	Intent         Intent          `json:"intent"`
	Candidates     []Candidate     `json:"candidates"`
	ConflictGroups []ConflictGroup `json:"conflictGroups"`
}

func constraints(tool registry.Tool, intent Intent) []string {
	var reasons []string
	if intent.MaxCostPerCall != nil && tool.Cost.PerCall > *intent.MaxCostPerCall {
		reasons = append(reasons, "cost above budget")
	}
	if intent.MaxP95Millis != nil && tool.Latency.P95Millis > *intent.MaxP95Millis {
		reasons = append(reasons, "p95 latency above limit")
	}
	if allowed := intent.scopeAllowed(); allowed != nil {
		for _, scope := range tool.RequiredScopes {
			if !allowed[scope] {
				reasons = append(reasons, "missing scope: "+scope)
			}
		}
	}
	return reasons
}

func scoreTool(tool registry.Tool, intent Intent, requested map[string]bool, tokens []string, text string) (Candidate, bool) {
	matched := make(map[string]bool)
	for capability := range tool.CapabilitySet() {
		if requested[capability] {
			matched[capability] = true
		}
	}
	var hits []string
	for _, keyword := range tool.Keywords {
		if keywordHits(keyword, tokens, text) {
			hits = append(hits, keyword)
		}
	}
	if len(matched) == 0 && len(hits) == 0 {
		return Candidate{}, false
	}
	if tool.Deprecated {
		return Candidate{}, false
	}
	if len(matched) == 0 {
		for _, capability := range tool.Capabilities {
			matched[capability] = true
		}
	}
	candidate := Candidate{
		Tool:           tool,
		MatchedOn:      keys(matched),
		KeywordHits:    sortedCopy(hits),
		Score:          len(matched)*10 + len(hits),
		BlockedReasons: constraints(tool, intent),
		Fingerprint:    tool.Fingerprint(),
	}
	return candidate, true
}

func keywordHits(keyword string, tokens []string, text string) bool {
	for _, token := range tokens {
		if keyword == token {
			return true
		}
	}
	return strings.Contains(text, keyword)
}

func Match(reg *registry.Registry, intent Intent) Report {
	requested := make(map[string]bool)
	for _, capability := range intent.Capabilities {
		requested[capability] = true
	}
	tokens := intent.tokens()

	candidates := make([]Candidate, 0)
	byID := make(map[string]int)
	for _, tool := range reg.Tools {
		candidate, ok := scoreTool(tool, intent, requested, tokens, intent.normalizedText())
		if !ok {
			continue
		}
		byID[candidate.Tool.ID] = len(candidates)
		candidates = append(candidates, candidate)
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].Score != candidates[j].Score {
			return candidates[i].Score > candidates[j].Score
		}
		return candidates[i].Tool.ID < candidates[j].Tool.ID
	})

	groupIndex := make(map[string]int)
	groups := make([]ConflictGroup, 0)
	for _, candidate := range candidates {
		if len(candidate.BlockedReasons) > 0 {
			continue
		}
		for _, capability := range candidate.MatchedOn {
			idx, ok := groupIndex[capability]
			if !ok {
				idx = len(groups)
				groupIndex[capability] = idx
				groups = append(groups, ConflictGroup{Capability: capability})
			}
			groups[idx].Candidates = append(groups[idx].Candidates, candidate)
		}
	}

	conflicts := make([]ConflictGroup, 0, len(groups))
	for _, group := range groups {
		if len(group.Candidates) > 1 {
			sort.SliceStable(group.Candidates, func(i, j int) bool {
				return group.Candidates[i].Tool.ID < group.Candidates[j].Tool.ID
			})
			conflicts = append(conflicts, group)
		}
	}
	sort.SliceStable(conflicts, func(i, j int) bool {
		return conflicts[i].Capability < conflicts[j].Capability
	})

	return Report{Intent: intent, Candidates: candidates, ConflictGroups: conflicts}
}

func keys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for value := range set {
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func sortedCopy(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}
