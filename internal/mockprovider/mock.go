// Package mockprovider is a deterministic local provider used by the send path
// and by the token-count sample command. It never makes network calls.
package mockprovider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"example.com/modelbudget/internal/model"
	"example.com/modelbudget/internal/tokenizer"
)

// SendRequest is the fully resolved request handed to the mock provider.
type SendRequest struct {
	Model           model.Info
	Tokenizer       *tokenizer.Tokenizer
	Chat            model.ChatRequest
	MaxOutputTokens int
	PromptTokens    int
}

// Usage is the provider-reported token usage for a mock response.
type Usage struct {
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
	TotalTokens      int    `json:"total_tokens"`
	Source           string `json:"source"`
}

// Response is a local mock completion.
type Response struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Content string `json:"content"`
	Usage   Usage  `json:"usage"`
}

// Provider is a deterministic, in-process mock.
type Provider struct {
	registry *model.Registry
}

// New returns a mock provider bound to a model catalog.
func New(registry *model.Registry) (*Provider, error) {
	if registry == nil {
		return nil, fmt.Errorf("mockprovider: registry is required")
	}
	return &Provider{registry: registry}, nil
}

// Send produces a completion whose length fits within MaxOutputTokens.
func (p *Provider) Send(_ context.Context, req SendRequest) (Response, error) {
	if req.Tokenizer == nil {
		return Response{}, fmt.Errorf("mockprovider: tokenizer is required")
	}
	if req.MaxOutputTokens < 1 {
		return Response{}, fmt.Errorf("mockprovider: max output tokens must be positive")
	}

	sum := sha256.Sum256([]byte(req.Model.ID + "\x00" + promptFingerprint(req.Chat)))
	hash := hex.EncodeToString(sum[:])
	target := 16 + int(sum[0]%32)
	if target > req.MaxOutputTokens {
		target = req.MaxOutputTokens
	}
	content := truncateToTokens(req.Tokenizer,
		fmt.Sprintf("[mock:%s] local deterministic completion.", hash[:12]), target)
	completionTokens := req.Tokenizer.Count(content).Tokens
	return Response{
		ID:      "mock_" + hash[:16],
		Model:   req.Model.ID,
		Content: content,
		Usage: Usage{
			PromptTokens:     req.PromptTokens,
			CompletionTokens: completionTokens,
			TotalTokens:      req.PromptTokens + completionTokens,
			Source:           "mockprovider:local tokenizer:" + req.Tokenizer.ID() + "@" + req.Tokenizer.Version(),
		},
	}, nil
}

func promptFingerprint(req model.ChatRequest) string {
	var b strings.Builder
	b.WriteString(req.System)
	b.WriteByte(0)
	for _, message := range req.Messages {
		b.WriteString(message.Role)
		b.WriteByte(0)
		b.WriteString(message.Name)
		b.WriteByte(0)
		b.WriteString(message.Content)
		b.WriteByte(0)
	}
	for _, tool := range req.Tools {
		b.Write(tool)
		b.WriteByte(0)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// truncateToTokens keeps a prefix whose estimate is at most limit tokens.
func truncateToTokens(tok *tokenizer.Tokenizer, text string, limit int) string {
	if tok.Count(text).Tokens <= limit {
		return text
	}
	lo, hi := 0, len(text)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if tok.Count(text[:mid]).Tokens <= limit {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	for lo > 0 && text[lo-1] == '\x00' {
		lo--
	}
	if lo == 0 {
		return ""
	}
	return text[:lo]
}
