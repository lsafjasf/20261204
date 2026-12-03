// Package knowledge 实现按生效期、失效期与替换关系过滤版本的知识检索，
// 包含证据集版本隔离、答案选择性过期、JSON 快照与审计留痕。
package knowledge

import "time"

// AnswerStatus 答案生命周期状态。
type AnswerStatus string

const (
	AnswerActive  AnswerStatus = "active"
	AnswerExpired AnswerStatus = "expired"
)

// Fragment 是知识片段，必须归属于某个文档版本。
type Fragment struct {
	ID        string
	VersionID string
	Title     string
	Content   string
	Tags      []string
}

// Version 是文档的一个版本，携带生效期、失效期与替换关系。
// 生效区间为左闭右开 [EffectiveFrom, ExpiredAt)；ExpiredAt 为 nil 表示尚未失效。
type Version struct {
	ID            string
	DocumentID    string
	DocumentTitle string
	EffectiveFrom time.Time
	ExpiredAt     *time.Time
	Replaces      string // 被本版本替换的旧版本 ID，空串表示无替换关系
	Fragments     []*Fragment
}

// EffectiveAt 仅使用 Go 标准库 time.Time 比较时点 t 是否落在生效区间内。
func (v *Version) EffectiveAt(t time.Time) bool {
	if t.Before(v.EffectiveFrom) {
		return false
	}
	if v.ExpiredAt != nil && !t.Before(*v.ExpiredAt) {
		return false
	}
	return true
}

// EvidenceFragment 是进入证据集的不可变片段快照。
type EvidenceFragment struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Content string `json:"content"`
}

// EvidenceSet 是一次检索引用的证据集，同一证据集内只允许出现同一版本的片段。
type EvidenceSet struct {
	ID         string
	DocumentID string
	VersionID  string
	Fragments  []EvidenceFragment
	Digest     string
	CreatedAt  time.Time
}

// Answer 是检索答案，持有证据集与磁盘 JSON 快照路径。
type Answer struct {
	ID            string
	Query         string
	QueryAt       time.Time
	Content       string
	CreatedAt     time.Time
	Status        AnswerStatus
	Evidence      *EvidenceSet
	SnapshotPath  string
	ExpiredReason string
	AuditID       string
}
