package rank

import "math"

// Round2 保留两位小数。
func Round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// EffectiveScore 计算来源在某条 claim 上的有效得分：
// 权威基数 × 权威等级 × 适用范围 × (时效权重×时效 + 相关度权重×相关度)。
func EffectiveScore(authorityLevel int, applicability, recency, relevance float64, rules Rules) float64 {
	weighted := rules.RecencyWeight*recency + rules.RelevanceWeight*relevance
	return Round2(rules.AuthorityBase * float64(authorityLevel) * applicability * weighted)
}
