package main

import "time"

// Event 是一条脱敏后的 AI 审计日志事件。
type Event struct {
	ID        string         `json:"id"`
	Timestamp time.Time      `json:"timestamp"`
	Caller    string         `json:"caller"`
	Tool      string         `json:"tool"`
	Risk      string         `json:"risk"` // low | medium | high | critical
	Summary   string         `json:"summary"`
	Args      map[string]any `json:"args"`   // 已脱敏
	Result    map[string]any `json:"result"` // 已脱敏
	TraceID   string         `json:"trace_id"`
}

// Trace 是与事件关联的调用链。
type Trace struct {
	ID     string      `json:"id"`
	Spans  []TraceSpan `json:"spans"`
	Status string      `json:"status"`
}

type TraceSpan struct {
	Name     string `json:"name"`
	Service  string `json:"service"`
	StartMS  int64  `json:"start_ms"`
	Duration int64  `json:"duration_ms"`
	Detail   string `json:"detail"` // 已脱敏
}

// QueryPlan 是自然语言问题解析出的结构化过滤条件。
type QueryPlan struct {
	Question  string    `json:"question"`
	From      time.Time `json:"from,omitempty"`
	To        time.Time `json:"to,omitempty"`
	Callers   []string  `json:"callers,omitempty"`
	Tools     []string  `json:"tools,omitempty"`
	Risks     []string  `json:"risks,omitempty"`
	Keyword   string    `json:"keyword,omitempty"`
	Rationale []string  `json:"rationale"` // 每条过滤条件的来源说明
}

// SavedQuery 只保存问题与计划，不保存结果，执行时重新计算并套用字段权限。
type SavedQuery struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Question  string    `json:"question"`
	Plan      QueryPlan `json:"plan"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

// EventView 是按字段权限过滤后返回给前端的事件视图。
type EventView struct {
	ID        string         `json:"id"`
	Timestamp time.Time      `json:"timestamp"`
	Caller    string         `json:"caller,omitempty"`
	Tool      string         `json:"tool,omitempty"`
	Risk      string         `json:"risk,omitempty"`
	Summary   string         `json:"summary,omitempty"`
	Args      map[string]any `json:"args,omitempty"`
	Result    map[string]any `json:"result,omitempty"`
	TraceID   string         `json:"trace_id,omitempty"`
	Trace     *Trace         `json:"trace,omitempty"`
}

type QueryResult struct {
	Plan       QueryPlan   `json:"plan"`
	Total      int         `json:"total"`
	Events     []EventView `json:"events"`
	ComputedAt time.Time   `json:"computed_at"`
	DataDigest string      `json:"data_digest"` // 数据文件指纹，日志更新后变化
}
