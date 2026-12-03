package rank

import "time"

// Query 描述一次排序请求的上下文。
type Query struct {
	Topic    string `json:"topic"`
	Language string `json:"language"`
	Region   string `json:"region"`
}

// Scope 描述来源的适用范围；"*" 表示通配，地区 "global" 适配任意地区。
type Scope struct {
	Topics    []string `json:"topics"`
	Languages []string `json:"languages"`
	Regions   []string `json:"regions"`
}

// Source 配置权威等级、适用范围与更新时间。
type Source struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	URL            string    `json:"url"`
	AuthorityLevel int       `json:"authority_level"`
	Scopes         Scope     `json:"scopes"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// Evidence 是某条 claim 在某个来源中的相关度证据。
type Evidence struct {
	SourceID  string  `json:"source_id"`
	Relevance float64 `json:"relevance"`
}

// Claim 是同一 claim_key 下的一种说法。
type Claim struct {
	Key       string     `json:"key"`
	Text      string     `json:"text"`
	Evidences []Evidence `json:"evidences"`
}

// Rules 是可版本化的权威规则；版本变化会触发全量重算。
type Rules struct {
	Version           int       `json:"version"`
	AuthorityBase     float64   `json:"authority_base"`
	RecencyHalfLife   float64   `json:"recency_half_life_days"`
	RecencyWeight     float64   `json:"recency_weight"`
	RelevanceWeight   float64   `json:"relevance_weight"`
	StaleBelowRecency float64   `json:"stale_below_recency"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// Override 是管理员覆盖记录，必须携带理由与有效期。
type Override struct {
	ID        string    `json:"id"`
	Admin     string    `json:"admin"`
	ClaimKey  string    `json:"claim_key"`
	Claim     string    `json:"claim"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Valid 判断覆盖是否在有效期内。
func (o Override) Valid(now time.Time) bool {
	return !now.Before(o.CreatedAt) && now.Before(o.ExpiresAt)
}
