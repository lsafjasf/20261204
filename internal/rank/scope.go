package rank

import (
	"math"
	"time"
)

// Evaluation 是来源相对某次查询的适用范围与时效评估。
type Evaluation struct {
	Applicability float64
	MatchedScopes []string
	TopicApplies  bool
	Recency       float64
	Stale         bool
}

// matchValue 命中规则："*" 通配所有值；地区模式中 "global" 适配任意地区。
func matchValue(patterns []string, value string, globalOK bool) bool {
	for _, p := range patterns {
		if p == "*" || p == value {
			return true
		}
		if globalOK && p == "global" {
			return true
		}
	}
	return false
}

// EvaluateSource 计算来源对查询的适用度、命中范围、时效与过期标记。
// 适用度 = 命中维度数 / 3；主题不匹配时适用度直接归零。
func EvaluateSource(src Source, q Query, now time.Time, rules Rules) Evaluation {
	matched := []string{}
	topicOK := matchValue(src.Scopes.Topics, q.Topic, false)
	if topicOK {
		matched = append(matched, "topic:"+q.Topic)
	}
	if matchValue(src.Scopes.Languages, q.Language, false) {
		matched = append(matched, "language:"+q.Language)
	}
	if matchValue(src.Scopes.Regions, q.Region, true) {
		matched = append(matched, "region:"+q.Region)
	}
	applicability := float64(len(matched)) / 3.0
	if !topicOK {
		applicability = 0
	}
	ageDays := now.Sub(src.UpdatedAt).Hours() / 24
	recency := math.Pow(2, -ageDays/rules.RecencyHalfLife)
	recency = math.Max(0, math.Min(1, recency))
	return Evaluation{
		Applicability: applicability,
		MatchedScopes: matched,
		TopicApplies:  topicOK,
		Recency:       recency,
		Stale:         recency < rules.StaleBelowRecency,
	}
}
