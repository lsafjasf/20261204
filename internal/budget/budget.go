// Package budget computes a request budget against the requested model's actual
// tokenizer and context window before any provider call is made.
package budget

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"

	"example.com/modelbudget/internal/model"
	"example.com/modelbudget/internal/tokenizer"
)

// Counter is implemented by the JSON-backed cache. A false hit means the value
// was recomputed and should be persisted by the implementation.
type Counter interface {
	Count(modelID string, tok *tokenizer.Tokenizer, kind, text string) (tokenizer.Count, bool, error)
}

// Policy controls the safety reserve added on top of input and output tokens.
type Policy struct {
	SafetyMargin int
}

// Option configures an Engine.
type Option func(*Engine)

// WithSafetyMargin overrides the default safety reserve.
func WithSafetyMargin(tokens int) Option {
	return func(e *Engine) { e.policy.SafetyMargin = tokens }
}

// Engine evaluates requests against a model catalog.
type Engine struct {
	registry *model.Registry
	counter  Counter
	policy   Policy
}

// New creates a budget engine. counter may be nil when persistence is not
// required; in that case counts come straight from the versioned tokenizer.
func New(registry *model.Registry, counter Counter, options ...Option) (*Engine, error) {
	if registry == nil {
		return nil, fmt.Errorf("budget: registry is required")
	}
	e := &Engine{registry: registry, counter: counter, policy: Policy{SafetyMargin: 1024}}
	for _, option := range options {
		option(e)
	}
	if e.policy.SafetyMargin < 0 {
		return nil, fmt.Errorf("budget: safety margin must not be negative")
	}
	return e, nil
}

// Registry exposes the catalog used by the engine.
func (e *Engine) Registry() *model.Registry { return e.registry }

// Source identifies where a budget value came from.
type Source struct {
	Field  string `json:"field"`
	Kind   string `json:"kind"`
	Ref    string `json:"ref"`
	Detail string `json:"detail"`
}

// TokenizerInfo is the resolved tokenizer provenance for a report.
type TokenizerInfo struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Source  string `json:"source"`
}

// CacheStats records tokenizer-cache behavior for this report.
type CacheStats struct {
	Enabled bool `json:"enabled"`
	Hits    int  `json:"hits"`
	Misses  int  `json:"misses"`
}

// InputBudget breaks down the input side of the request.
type InputBudget struct {
	System          int                      `json:"system_tokens"`
	Messages        int                      `json:"message_tokens"`
	Tools           int                      `json:"tool_tokens"`
	RequestOverhead int                      `json:"request_overhead"`
	Total           int                      `json:"total_tokens"`
	Details         []tokenizer.MessageCount `json:"message_details"`
}

// OutputBudget records the reserved completion tokens.
type OutputBudget struct {
	Requested int  `json:"requested_tokens"`
	Reserved  int  `json:"reserved_tokens"`
	Defaulted bool `json:"defaulted"`
}

// Fragment is the portion of input that does not fit in the model window.
type Fragment struct {
	ID      string `json:"id"`
	Path    string `json:"path"`
	Reason  string `json:"reason"`
	Text    string `json:"text"`
	Preview string `json:"preview"`
	Tokens  int    `json:"tokens"`
	Bytes   int    `json:"bytes"`
	SHA256  string `json:"sha256"`
}

// Report is the complete, provenance-carrying budget view.
type Report struct {
	RequestID      string        `json:"request_id"`
	Model          model.Info    `json:"model"`
	Tokenizer      TokenizerInfo `json:"tokenizer"`
	Input          InputBudget   `json:"input"`
	Output         OutputBudget  `json:"output"`
	ContextWindow  int           `json:"context_window"`
	SafetyMargin   int           `json:"safety_margin"`
	InputAllowance int           `json:"input_allowance"`
	UsedTokens     int           `json:"used_tokens"`
	Remaining      int           `json:"remaining_tokens"`
	OverLimit      int           `json:"over_limit_tokens"`
	Fits           bool          `json:"fits"`
	Warnings       []string      `json:"warnings,omitempty"`
	Cache          CacheStats    `json:"cache"`
	Sources        []Source      `json:"sources"`
	Fragments      []Fragment    `json:"fragments,omitempty"`
}

func newRequestID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "local-budget-request"
	}
	return "req_" + hex.EncodeToString(b[:])
}

// OutputLimitError means the requested output reservation is impossible for the
// selected model. It is a request error, not a context-overflow report.
type OutputLimitError struct {
	Model     string
	Requested int
	Max       int
}

func (e *OutputLimitError) Error() string {
	return fmt.Sprintf("max_output_tokens=%d exceeds %s limit %d", e.Requested, e.Model, e.Max)
}
