// Package model owns the provider catalog: which model uses which tokenizer,
// and the model's real context/output limits. Budget calculations resolve the
// requested model ID through this catalog instead of using a global default.
package model

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"example.com/modelbudget/internal/tokenizer"
)

// Info describes one model exposed by a provider.
type Info struct {
	ID                  string `json:"id"`
	Provider            string `json:"provider"`
	TokenizerID         string `json:"tokenizer_id"`
	ContextWindow       int    `json:"context_window"`
	DefaultOutputTokens int    `json:"default_output_tokens"`
	MaxOutputTokens     int    `json:"max_output_tokens"`
	WindowSource        string `json:"window_source"`
}

// Message is one request turn.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	Name    string `json:"name,omitempty"`
}

// ChatRequest is the request shape accepted by the budget and send APIs.
type ChatRequest struct {
	Model           string            `json:"model"`
	System          string            `json:"system,omitempty"`
	Messages        []Message         `json:"messages"`
	Tools           []json.RawMessage `json:"tools,omitempty"`
	MaxOutputTokens int               `json:"max_output_tokens,omitempty"`
}

// Validate checks request-level invariants. Model support is checked by the
// registry when the request is resolved.
func (r ChatRequest) Validate() error {
	if strings.TrimSpace(r.Model) == "" {
		return &ValidationError{Field: "model", Problem: "model is required"}
	}
	if r.MaxOutputTokens < 0 {
		return &ValidationError{Field: "max_output_tokens", Problem: "must not be negative"}
	}
	for i, message := range r.Messages {
		if strings.TrimSpace(message.Role) == "" {
			return &ValidationError{Field: fmt.Sprintf("messages[%d].role", i), Problem: "role is required"}
		}
	}
	for i, tool := range r.Tools {
		if len(tool) == 0 || !json.Valid(tool) {
			return &ValidationError{Field: fmt.Sprintf("tools[%d]", i), Problem: "is not valid JSON"}
		}
	}
	return nil
}

// TokenizerChat converts the request into the tokenizer-facing shape.
func (r ChatRequest) TokenizerChat() tokenizer.Chat {
	chat := tokenizer.Chat{System: r.System, Messages: make([]tokenizer.Message, len(r.Messages))}
	for i, message := range r.Messages {
		chat.Messages[i] = tokenizer.Message{Role: message.Role, Content: message.Content, Name: message.Name}
	}
	if len(r.Tools) > 0 {
		chat.Tools = make([]string, len(r.Tools))
		for i, tool := range r.Tools {
			chat.Tools[i] = string(tool)
		}
	}
	return chat
}

// Registry resolves model IDs and owns the tokenizers they reference.
type Registry struct {
	infos      map[string]Info
	tokenizers map[string]*tokenizer.Tokenizer
}

// UnknownModelError reports a model ID that is not in the catalog.
type UnknownModelError struct {
	ID        string
	Available []string
}

// ValidationError reports a malformed request field.
type ValidationError struct {
	Field   string
	Problem string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("model: %s %s", e.Field, e.Problem)
}

func (e *UnknownModelError) Error() string {
	return fmt.Sprintf("model: unknown model %q (available: %s)", e.ID, strings.Join(e.Available, ", "))
}

// NewRegistry builds a registry. It rejects duplicate model IDs and missing
// tokenizer references so misconfiguration cannot silently change budgets.
func NewRegistry(infos []Info, tokenizers []*tokenizer.Tokenizer) (*Registry, error) {
	r := &Registry{
		infos:      make(map[string]Info, len(infos)),
		tokenizers: make(map[string]*tokenizer.Tokenizer, len(tokenizers)),
	}
	for _, tok := range tokenizers {
		if tok == nil {
			return nil, fmt.Errorf("model: nil tokenizer")
		}
		if _, exists := r.tokenizers[tok.ID()]; exists {
			return nil, fmt.Errorf("model: duplicate tokenizer %q", tok.ID())
		}
		r.tokenizers[tok.ID()] = tok
	}
	for _, info := range infos {
		switch {
		case strings.TrimSpace(info.ID) == "":
			return nil, fmt.Errorf("model: empty model id")
		case strings.TrimSpace(info.Provider) == "":
			return nil, fmt.Errorf("model %q: provider is required", info.ID)
		case info.ContextWindow < 1:
			return nil, fmt.Errorf("model %q: context window must be positive", info.ID)
		case info.DefaultOutputTokens < 0 || info.MaxOutputTokens < 1:
			return nil, fmt.Errorf("model %q: invalid output limits", info.ID)
		case info.DefaultOutputTokens > info.MaxOutputTokens:
			return nil, fmt.Errorf("model %q: default output exceeds max output", info.ID)
		}
		if _, exists := r.infos[info.ID]; exists {
			return nil, fmt.Errorf("model: duplicate model %q", info.ID)
		}
		if _, ok := r.tokenizers[info.TokenizerID]; !ok {
			return nil, fmt.Errorf("model %q: unknown tokenizer %q", info.ID, info.TokenizerID)
		}
		if info.WindowSource == "" {
			info.WindowSource = "registry:" + info.ID
		}
		r.infos[info.ID] = info
	}
	return r, nil
}

// Resolve returns the exact model requested and its tokenizer.
func (r *Registry) Resolve(id string) (Info, *tokenizer.Tokenizer, error) {
	info, ok := r.infos[id]
	if !ok {
		available := r.ModelIDs()
		return Info{}, nil, &UnknownModelError{ID: id, Available: available}
	}
	return info, r.tokenizers[info.TokenizerID], nil
}

// ModelIDs returns the sorted model IDs in the catalog.
func (r *Registry) ModelIDs() []string {
	ids := make([]string, 0, len(r.infos))
	for id := range r.infos {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// Models returns a stable copy of the catalog.
func (r *Registry) Models() []Info {
	infos := make([]Info, 0, len(r.infos))
	for _, id := range r.ModelIDs() {
		infos = append(infos, r.infos[id])
	}
	return infos
}

// Tokenizers returns tokenizers sorted by ID.
func (r *Registry) Tokenizers() []*tokenizer.Tokenizer {
	keys := make([]string, 0, len(r.tokenizers))
	for id := range r.tokenizers {
		keys = append(keys, id)
	}
	sort.Strings(keys)
	out := make([]*tokenizer.Tokenizer, 0, len(keys))
	for _, id := range keys {
		out = append(out, r.tokenizers[id])
	}
	return out
}
