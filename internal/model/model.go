// Package model 定义多来源资料字段归一的统一模型与持久化结构。
package model

import "time"

// 统一模型的五个规范字段键。
const (
	FieldTitle           = "title"
	FieldVersion         = "version"
	FieldEffectivePeriod = "effectivePeriod"
	FieldAuthor          = "author"
	FieldPermission      = "permission"
)

// FieldLabels 是规范字段的中文展示名。
var FieldLabels = map[string]string{
	FieldTitle:           "标题",
	FieldVersion:         "版本",
	FieldEffectivePeriod: "生效期",
	FieldAuthor:          "作者",
	FieldPermission:      "权限",
}

// CanonicalFields 规定字段在统一模型中的固定顺序。
var CanonicalFields = []string{
	FieldTitle,
	FieldVersion,
	FieldEffectivePeriod,
	FieldAuthor,
	FieldPermission,
}

// 字段级状态。
const (
	StatusAligned  = "aligned"  // 各来源归一结果一致
	StatusConflict = "conflict" // 归一结果不一致，需并列展示来源
	StatusMissing  = "missing"  // 所有来源均未提供该字段
	StatusUnmapped = "unmapped" // 有原值但无候选命中，已保留原值
)

// 单来源字段值状态。
const (
	SourceOK       = "ok"
	SourceMissing  = "missing"
	SourceUnmapped = "unmapped"
)

// MissingEntry.Kind 取值。
const (
	MissingKindAbsent   = "field_absent"   // 来源记录中缺少该原生字段
	MissingKindUnmapped = "value_unmapped" // 有值但归一候选未命中
)

// SourceInfo 描述一个资料来源。
type SourceInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Priority int    `json:"priority"`
}

// RawRecord 是单个来源提交的一条文档记录，Fields 使用来源原生字段名。
type RawRecord struct {
	SourceID string            `json:"sourceId"`
	Fields   map[string]string `json:"fields"`
}

// RawDocument 是同一逻辑文档在多个来源下的原始记录集合。
type RawDocument struct {
	DocID   string      `json:"docId"`
	Title   string      `json:"title,omitempty"`
	Records []RawRecord `json:"records"`
}

// SourceBundle 对应 mock/sources.json。
type SourceBundle struct {
	Sources   []SourceInfo  `json:"sources"`
	Documents []RawDocument `json:"documents"`
}

// SpecMeta 是归一规范的版本元数据。
type SpecMeta struct {
	Version     string `json:"version"`
	Name        string `json:"name"`
	Source      string `json:"source"`
	PublishedAt string `json:"publishedAt"`
	Description string `json:"description"`
}

// AliasRule 把某来源的原生字段名映射到统一规范字段。
type AliasRule struct {
	ID          string `json:"id"`
	SourceID    string `json:"sourceId"`
	RawField    string `json:"rawField"`
	Field       string `json:"field"`
	Source      string `json:"source"`
	Description string `json:"description,omitempty"`
}

// Candidate 是本地 mock 提供的字段归一候选。
type Candidate struct {
	ID        string   `json:"id"`
	Raw       string   `json:"raw"`
	Aliases   []string `json:"aliases,omitempty"`
	Canonical string   `json:"canonical"`
	Label     string   `json:"label,omitempty"`
	Note      string   `json:"note,omitempty"`
}

// Rule 描述一个规范字段的归一规则；Type 为 text|semver|period|dict。
type Rule struct {
	ID         string      `json:"id"`
	Field      string      `json:"field"`
	Type       string      `json:"type"`
	Source     string      `json:"source"`
	Steps      []string    `json:"steps,omitempty"`
	Formats    []string    `json:"formats,omitempty"`
	Separators []string    `json:"separators,omitempty"`
	Candidates []Candidate `json:"candidates,omitempty"`
	Note       string      `json:"note,omitempty"`
}

// Spec 对应一份 mock/mappings*.json 规范。
type Spec struct {
	Spec         SpecMeta    `json:"spec"`
	FieldAliases []AliasRule `json:"fieldAliases"`
	Rules        []Rule      `json:"rules"`
}

// Period 是生效期的结构化 ISO 区间；单日时 End 为空。
type Period struct {
	Start string `json:"start,omitempty"`
	End   string `json:"end,omitempty"`
}

// MappingRef 记录一次字段归一的映射依据与来源指针。
type MappingRef struct {
	Stage       string `json:"stage"` // alias|normalize|candidate|passthrough
	RuleID      string `json:"ruleId,omitempty"`
	EntryID     string `json:"entryId,omitempty"`
	Source      string `json:"source"`
	SpecVersion string `json:"specVersion"`
	Detail      string `json:"detail,omitempty"`
}

// SourceFieldValue 是某个来源对某规范字段的原始值与归一结果。
type SourceFieldValue struct {
	SourceID   string       `json:"sourceId"`
	SourceName string       `json:"sourceName"`
	Priority   int          `json:"priority"`
	RawField   string       `json:"rawField"`
	Present    bool         `json:"present"`
	Raw        string       `json:"raw"`
	Value      string       `json:"value"`
	Status     string       `json:"status"`
	Period     *Period      `json:"period,omitempty"`
	Mapping    []MappingRef `json:"mapping"`
}

// CandidateView 是页面/API 展示用的候选及其命中状态。
type CandidateView struct {
	ID        string   `json:"id"`
	Raw       string   `json:"raw"`
	Aliases   []string `json:"aliases,omitempty"`
	Canonical string   `json:"canonical"`
	Label     string   `json:"label,omitempty"`
	Matched   bool     `json:"matched"`
}

// ConflictSide 是冲突字段中一个来源的并列展示项。
type ConflictSide struct {
	SourceID   string  `json:"sourceId"`
	SourceName string  `json:"sourceName"`
	Priority   int     `json:"priority"`
	RawField   string  `json:"rawField"`
	Raw        string  `json:"raw"`
	Value      string  `json:"value"`
	Period     *Period `json:"period,omitempty"`
	Status     string  `json:"status"`
}

// ConflictInfo 汇总冲突字段的全部来源侧。
type ConflictInfo struct {
	Reason string         `json:"reason"`
	Sides  []ConflictSide `json:"sides"`
}

// FieldResult 是统一模型中一个规范字段的完整归一结果。
type FieldResult struct {
	Field           string             `json:"field"`
	Label           string             `json:"label"`
	Status          string             `json:"status"`
	Value           string             `json:"value"`
	Period          *Period            `json:"period,omitempty"`
	PrimarySourceID string             `json:"primarySourceId,omitempty"`
	Sources         []SourceFieldValue `json:"sources"`
	Candidates      []CandidateView    `json:"candidates,omitempty"`
	RuleID          string             `json:"ruleId,omitempty"`
	RuleType        string             `json:"ruleType,omitempty"`
	MappingSources  []string           `json:"mappingSources"`
	Conflict        *ConflictInfo      `json:"conflict,omitempty"`
}

// UnifiedDocument 是归一后的统一文档模型（服务结果）。
type UnifiedDocument struct {
	DocID        string                  `json:"docId"`
	LogicalTitle string                  `json:"logicalTitle,omitempty"`
	FieldOrder   []string                `json:"fieldOrder"`
	Fields       map[string]*FieldResult `json:"fields"`
	SpecVersion  string                  `json:"specVersion"`
	RunID        string                  `json:"runId"`
	ComputedAt   time.Time               `json:"computedAt"`
	SourceHash   string                  `json:"sourceHash"`
	Checksum     string                  `json:"checksum"`
}

// MissingEntry 是缺失/未命中来源的留存记录。
type MissingEntry struct {
	ID           string    `json:"id"`
	RunID        string    `json:"runId"`
	SpecVersion  string    `json:"specVersion"`
	DocID        string    `json:"docId"`
	LogicalTitle string    `json:"logicalTitle,omitempty"`
	Field        string    `json:"field"`
	FieldLabel   string    `json:"fieldLabel"`
	SourceID     string    `json:"sourceId"`
	SourceName   string    `json:"sourceName"`
	RawField     string    `json:"rawField"`
	Kind         string    `json:"kind"`
	Raw          string    `json:"raw,omitempty"`
	Detail       string    `json:"detail"`
	FoundAt      time.Time `json:"foundAt"`
}

// ConflictEntry 是冲突字段来源的留存记录。
type ConflictEntry struct {
	ID           string         `json:"id"`
	RunID        string         `json:"runId"`
	SpecVersion  string         `json:"specVersion"`
	DocID        string         `json:"docId"`
	LogicalTitle string         `json:"logicalTitle,omitempty"`
	Field        string         `json:"field"`
	FieldLabel   string         `json:"fieldLabel"`
	Reason       string         `json:"reason"`
	Sides        []ConflictSide `json:"sides"`
	FoundAt      time.Time      `json:"foundAt"`
}

// MissingReport 是 data/reports/missing.json 的文件结构。
type MissingReport struct {
	GeneratedAt       time.Time      `json:"generatedAt"`
	ActiveSpecVersion string         `json:"activeSpecVersion"`
	Count             int            `json:"count"`
	Entries           []MissingEntry `json:"entries"`
}

// ConflictReport 是 data/reports/conflicts.json 的文件结构。
type ConflictReport struct {
	GeneratedAt       time.Time       `json:"generatedAt"`
	ActiveSpecVersion string          `json:"activeSpecVersion"`
	Count             int             `json:"count"`
	Entries           []ConflictEntry `json:"entries"`
}

// TokenChange 描述规范 diff 中单个归一令牌候选的变化。
type TokenChange struct {
	Field        string `json:"field"`
	Token        string `json:"token"`
	EntryID      string `json:"entryId,omitempty"`
	Change       string `json:"change"` // added|removed|changed
	OldCanonical string `json:"oldCanonical,omitempty"`
	NewCanonical string `json:"newCanonical,omitempty"`
}

// RunSummary 记录一次初始化/重算运行（追加到 history/runs.jsonl）。
type RunSummary struct {
	RunID           string        `json:"runId"`
	StartedAt       time.Time     `json:"startedAt"`
	FinishedAt      time.Time     `json:"finishedAt"`
	Mode            string        `json:"mode"` // init|incremental
	SpecVersion     string        `json:"specVersion"`
	SpecSource      string        `json:"specSource"`
	Recomputed      []string      `json:"recomputed"`
	Skipped         []string      `json:"skipped"`
	ChangedAliasIDs []string      `json:"changedAliasIds,omitempty"`
	ChangedRuleIDs  []string      `json:"changedRuleIds,omitempty"`
	TokenChanges    []TokenChange `json:"tokenChanges,omitempty"`
	MissingCount    int           `json:"missingCount"`
	ConflictCount   int           `json:"conflictCount"`
	Note            string        `json:"note,omitempty"`
}

// MappingEvent 是一条不可变的字段映射历史事件（追加到 history/mapping_events.jsonl）。
type MappingEvent struct {
	Seq         int64        `json:"seq"`
	RunID       string       `json:"runId"`
	Ts          time.Time    `json:"ts"`
	Action      string       `json:"action"` // init|recomputed
	SpecVersion string       `json:"specVersion"`
	DocID       string       `json:"docId"`
	Field       string       `json:"field"`
	FieldLabel  string       `json:"fieldLabel"`
	SourceID    string       `json:"sourceId"`
	SourceName  string       `json:"sourceName"`
	RawField    string       `json:"rawField"`
	Present     bool         `json:"present"`
	Raw         string       `json:"raw"`
	Normalized  string       `json:"normalized"`
	Status      string       `json:"status"`
	Mapping     []MappingRef `json:"mapping"`
}

// State 是 data/state/results.json 的服务状态：当前规范快照与全部文档结果。
type State struct {
	ActiveSpecVersion string                      `json:"activeSpecVersion"`
	ActiveSpecName    string                      `json:"activeSpecName"`
	Specs             map[string]*Spec            `json:"specs"`
	Documents         map[string]*UnifiedDocument `json:"documents"`
	UpdatedAt         time.Time                   `json:"updatedAt"`
}
