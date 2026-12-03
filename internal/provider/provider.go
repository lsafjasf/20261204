package provider

import (
	"context"
	"errors"

	"capabilityrouter/internal/capability"
)

var (
	ErrIncompatibleParameter = errors.New("incompatible parameter for model capability")
	ErrContextExceeded       = errors.New("prompt exceeds model context window")
)

type ToolResult struct {
	CallID  string `json:"call_id"`
	Name    string `json:"name"`
	Content string `json:"content"`
	IsError bool   `json:"is_error"`
}

type CompletionRequest struct {
	ModelID         string
	Prompt          string
	Tools           []capability.Tool
	ToolResults     []ToolResult
	Images          []capability.ImageInput
	Structured      *capability.ResponseFormat
	ContextLength   int
	MaxOutputTokens int
	Stream          bool
}

type ToolCall struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type CompletionResponse struct {
	Text         string
	ToolCalls    []ToolCall
	FinishReason string
	InputTokens  int
	OutputTokens int
}

type StreamEvent struct {
	Text string `json:"text,omitempty"`
	Done bool   `json:"done,omitempty"`
}

type Vendor interface {
	Name() string
	Probe(ctx context.Context) ([]capability.ProbeModel, error)
	Complete(ctx context.Context, req CompletionRequest) (CompletionResponse, error)
	Stream(ctx context.Context, req CompletionRequest) (<-chan StreamEvent, <-chan error)
}
