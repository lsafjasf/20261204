package main

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

// Phase 标识模型调用链的阶段。
type Phase string

const (
	PhaseRequest   Phase = "request"
	PhaseRetrieval Phase = "retrieval"
	PhaseTool      Phase = "tool"
	PhaseResponse  Phase = "response"
)

// SpanKind 区分普通调用、重试与对冲请求。
type SpanKind string

const (
	KindPrimary SpanKind = "primary"
	KindRetry   SpanKind = "retry"
	KindHedge   SpanKind = "hedge"
)

// Span 是调用链中的一个节点，父子关系通过 ParentID 保留。
type Span struct {
	SpanID     string    `json:"span_id"`
	ParentID   string    `json:"parent_id,omitempty"`
	TraceID    string    `json:"trace_id"`
	BatchID    string    `json:"batch_id"`
	Phase      Phase     `json:"phase"`
	Kind       SpanKind  `json:"kind"`
	Attempt    int       `json:"attempt"`
	Name       string    `json:"name"`
	Start      time.Time `json:"start"`
	Duration   int64     `json:"duration_ms"`
	Status     string    `json:"status"` // ok | error
	Error      string    `json:"error,omitempty"`
	Note       string    `json:"note,omitempty"`
	RetryOf    string    `json:"retry_of,omitempty"`    // 重试来源 span
	HedgedWith []string  `json:"hedged_with,omitempty"` // 同组对冲 span
	// 敏感提示词仅以摘要与哈希留存， (来自本地 mock)
	PromptSummary string `json:"prompt_summary,omitempty"`
	PromptHash    string `json:"prompt_hash,omitempty"`
}

// Trace 汇总一次完整模型调用链。
type Trace struct {
	TraceID  string    `json:"trace_id"`
	BatchID  string    `json:"batch_id"`
	Item     string    `json:"item"`
	Start    time.Time `json:"start"`
	Duration int64     `json:"duration_ms"`
	Status   string    `json:"status"`
	Answer   string    `json:"answer,omitempty"`
	Spans    []*Span   `json:"spans"`
}

// Batch 是一组请求的按批次结果。
type Batch struct {
	BatchID  string    `json:"batch_id"`
	Start    time.Time `json:"start"`
	Duration int64     `json:"duration_ms"`
	Traces   []*Trace  `json:"traces"`
}

func newID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + "-" + hex.EncodeToString(b[:])
}
