package canonical

import "encoding/json"

// Provider names supported by the normalization layer.
const (
	ProviderOpenAI    = "openai"
	ProviderAnthropic = "anthropic"
	ProviderGemini    = "gemini"
)

// Finish reasons normalized across providers.
const (
	FinishStop      = "stop"
	FinishToolCalls = "tool_calls"
	FinishMaxTokens = "max_tokens"
	FinishSafety    = "safety_block"
	FinishError     = "error"
	FinishUnknown   = "unknown"
)

// Citation is a provider-neutral reference to external or retrieved content.
type Citation struct {
	Title   string `json:"title"`
	URL     string `json:"url,omitempty"`
	Snippet string `json:"snippet,omitempty"`
	Index   int    `json:"index"`
}

// ToolCall is a provider-neutral tool invocation request.
type ToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
	Index     int             `json:"index"`
}

// Error is a provider-neutral error description.
type Error struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

// Message is a normalized assistant message.
type Message struct {
	Role      string     `json:"role"`
	Content   string     `json:"content"`
	ToolCalls []ToolCall `json:"tool_calls,omitempty"`
	Citations []Citation `json:"citations,omitempty"`
}

// Response is the canonical envelope consumed by the business layer.
type Response struct {
	Provider     string    `json:"provider"`
	Model        string    `json:"model"`
	ID           string    `json:"id"`
	FinishReason string    `json:"finish_reason"`
	Messages     []Message `json:"messages"`
	Error        *Error    `json:"error,omitempty"`
	// Anomalies holds non-fatal normalization anomaly descriptions. Degraded
	// responses are still blocked from the business layer.
	Anomalies []string `json:"anomalies,omitempty"`
}

// HasAnomalies reports whether any field was normalized with an anomaly.
func (r *Response) HasAnomalies() bool { return len(r.Anomalies) > 0 }
