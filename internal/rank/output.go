package rank

import "time"

// SourceScore 是来源在某个 claim 下的评分明细。
type SourceScore struct {
	SourceID       string    `json:"source_id"`
	SourceName     string    `json:"source_name"`
	URL            string    `json:"url"`
	AuthorityLevel int       `json:"authority_level"`
	Applicability  float64   `json:"applicability"`
	Recency        float64   `json:"recency"`
	Relevance      float64   `json:"relevance"`
	EffectiveScore float64   `json:"effective_score"`
	UpdatedAt      time.Time `json:"updated_at"`
	Stale          bool      `json:"stale"`
	MatchedScopes  []string  `json:"matched_scopes"`
}

// Variant 是同一 claim_key 下的一种说法及其全部来源。
type Variant struct {
	ID          string        `json:"id"`
	Claim       string        `json:"claim"`
	Sources     []SourceScore `json:"sources"`
	BestScore   float64       `json:"best_score"`
	SourceCount int           `json:"source_count"`
	Overridden  bool          `json:"overridden"`
}

// Group 是同一 claim_key 下所有冲突说法的集合。
type Group struct {
	ID           string    `json:"id"`
	ClaimKey     string    `json:"claim_key"`
	Rank         int       `json:"rank"`
	BestScore    float64   `json:"best_score"`
	Variants     []Variant `json:"variants"`
	Conflict     bool      `json:"conflict"`
	SourceCount  int       `json:"source_count"`
	ConflictPage string    `json:"conflict_page"`
}

// Result 是一次排序的完整输出，保留所有冲突来源。
type Result struct {
	ID            string    `json:"id"`
	Query         Query     `json:"query"`
	RuleVersion   int       `json:"rule_version"`
	GeneratedAt   time.Time `json:"generated_at"`
	Groups        []Group   `json:"groups"`
	ConflictCount int       `json:"conflict_count"`
	SourceCount   int       `json:"source_count"`
}

// ConflictPageDoc 是由结果输出的冲突结果页内容。
type ConflictPageDoc struct {
	GroupID     string    `json:"group_id"`
	ClaimKey    string    `json:"claim_key"`
	RuleVersion int       `json:"rule_version"`
	GeneratedAt time.Time `json:"generated_at"`
	Group       Group     `json:"group"`
}

// RecomputeReport 记录一次受影响结果的重算。
type RecomputeReport struct {
	ChangedSources    []string  `json:"changed_sources"`
	RuleChanged       bool      `json:"rule_changed"`
	RuleVersion       int       `json:"rule_version"`
	AffectedClaimKeys []string  `json:"affected_claim_keys"`
	RecomputedGroups  int       `json:"recomputed_groups"`
	At                time.Time `json:"at"`
}
