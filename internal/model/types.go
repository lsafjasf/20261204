package model

import (
	"privacygate/internal/mask"
	"privacygate/internal/policy"
)

// ChatRequest is the inbound model invocation.
type ChatRequest struct {
	Model    string         `json:"model"`
	Purpose  string         `json:"purpose"`
	Messages []Message      `json:"messages"`
	Fields   map[string]any `json:"fields"`
}

// Message is one turn of free-form text.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ToPayload converts the request into the nested map sanitized by the engine.
func (r ChatRequest) ToPayload() map[string]any {
	messages := make([]any, 0, len(r.Messages))
	for _, m := range r.Messages {
		messages = append(messages, map[string]any{"role": m.Role, "content": m.Content})
	}
	payload := map[string]any{
		"model":    r.Model,
		"purpose":  r.Purpose,
		"messages": messages,
	}
	for k, v := range r.Fields {
		payload[k] = v
	}
	return payload
}

// ChatResponse is returned to the caller after response-side re-scanning.
type ChatResponse struct {
	Model          string          `json:"model"`
	Purpose        string          `json:"purpose"`
	Content        string          `json:"content"`
	RequestReport  mask.Report     `json:"requestReport"`
	ResponseReport mask.Report     `json:"responseReport"`
	PolicySnapshot policy.Snapshot `json:"policySnapshot"`
	CacheKey       string          `json:"cacheKey,omitempty"`
	CacheHit       bool            `json:"cacheHit"`
}

// AuditRecord persists one invocation: hits and the strategy snapshot.
type AuditRecord struct {
	ID             string          `json:"id"`
	At             string          `json:"at"`
	Model          string          `json:"model"`
	Purpose        string          `json:"purpose"`
	Stage          string          `json:"stage"`
	Stopped        bool            `json:"stopped"`
	StopReason     string          `json:"stopReason,omitempty"`
	PolicySnapshot policy.Snapshot `json:"policySnapshot"`
	RequestReport  mask.Report     `json:"requestReport"`
	ResponseReport *mask.Report    `json:"responseReport,omitempty"`
	CacheVersion   string          `json:"cacheVersion"`
	CacheHit       bool            `json:"cacheHit"`
}

// CacheEntry is one JSON file under the cache directory.
type CacheEntry struct {
	Key            string      `json:"key"`
	PolicyID       string      `json:"policyId"`
	PolicyVersion  string      `json:"policyVersion"`
	Model          string      `json:"model"`
	Purpose        string      `json:"purpose"`
	Content        string      `json:"content"`
	ResponseReport mask.Report `json:"responseReport"`
	CreatedAt      string      `json:"createdAt"`
}
