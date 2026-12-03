package capability

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type Capability string

const (
	ToolCalling    Capability = "tool_calling"
	Streaming      Capability = "streaming"
	StructuredJSON Capability = "structured_json"
	Multimodal     Capability = "multimodal"
	ContextLength  Capability = "context_length"
)

var orderedCapabilities = []Capability{
	ToolCalling,
	Streaming,
	StructuredJSON,
	Multimodal,
	ContextLength,
}

func AllCapabilities() []Capability {
	return append([]Capability(nil), orderedCapabilities...)
}

func ValidCapability(value Capability) bool {
	for _, candidate := range orderedCapabilities {
		if candidate == value {
			return true
		}
	}
	return false
}

func (c Capability) Label() string {
	switch c {
	case ToolCalling:
		return "工具调用"
	case Streaming:
		return "流式输出"
	case StructuredJSON:
		return "结构化 JSON"
	case Multimodal:
		return "多模态"
	case ContextLength:
		return "上下文长度"
	default:
		return string(c)
	}
}

type Capabilities struct {
	ToolCalling    bool `json:"tool_calling"`
	Streaming      bool `json:"streaming"`
	StructuredJSON bool `json:"structured_json"`
	Multimodal     bool `json:"multimodal"`
	ContextLength  int  `json:"context_length"`
}

func (c Capabilities) Supports(value Capability) bool {
	switch value {
	case ToolCalling:
		return c.ToolCalling
	case Streaming:
		return c.Streaming
	case StructuredJSON:
		return c.StructuredJSON
	case Multimodal:
		return c.Multimodal
	case ContextLength:
		return c.ContextLength > 0
	default:
		return false
	}
}

func (c Capabilities) Names() []Capability {
	names := make([]Capability, 0, len(orderedCapabilities))
	for _, value := range orderedCapabilities {
		if value == ContextLength {
			continue
		}
		if c.Supports(value) {
			names = append(names, value)
		}
	}
	return names
}

func (c Capabilities) Fingerprint() string {
	raw, _ := json.Marshal(c)
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

func (c Capabilities) Clone() Capabilities {
	return c
}

type Model struct {
	ID           string       `json:"id"`
	Provider     string       `json:"provider"`
	Name         string       `json:"name"`
	Capabilities Capabilities `json:"capabilities"`
	ProbedAt     time.Time    `json:"probed_at"`
	Fingerprint  string       `json:"fingerprint"`
}

type ToolFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type Tool struct {
	Type     string       `json:"type"`
	Function ToolFunction `json:"function"`
}

type ResponseFormat struct {
	Type   string          `json:"type"`
	Schema json.RawMessage `json:"schema,omitempty"`
}

type ImageInput struct {
	Name       string `json:"name,omitempty"`
	MediaType  string `json:"media_type,omitempty"`
	DataBase64 string `json:"data_base64,omitempty"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	Bytes      int    `json:"bytes,omitempty"`
}

type Request struct {
	RequestID            string          `json:"request_id,omitempty"`
	ModelID              string          `json:"model_id,omitempty"`
	Prompt               string          `json:"prompt"`
	RequiredCapabilities []Capability    `json:"required_capabilities,omitempty"`
	Tools                []Tool          `json:"tools,omitempty"`
	Stream               bool            `json:"stream,omitempty"`
	ResponseFormat       *ResponseFormat `json:"response_format,omitempty"`
	Images               []ImageInput    `json:"images,omitempty"`
	ContextLength        int             `json:"context_length,omitempty"`
	MaxOutputTokens      int             `json:"max_output_tokens,omitempty"`
}

type Payload struct {
	Prompt          string          `json:"prompt"`
	Tools           []Tool          `json:"tools,omitempty"`
	Stream          bool            `json:"stream"`
	ResponseFormat  *ResponseFormat `json:"response_format,omitempty"`
	Images          []ImageInput    `json:"images,omitempty"`
	ContextLength   int             `json:"context_length"`
	MaxOutputTokens int             `json:"max_output_tokens"`
	Truncated       bool            `json:"truncated"`
	OriginalTokens  int             `json:"original_tokens"`
	PromptTokens    int             `json:"prompt_tokens"`
}

type DegradationStep struct {
	Order            int        `json:"order"`
	Capability       Capability `json:"capability"`
	Label            string     `json:"label"`
	Strategy         string     `json:"strategy"`
	Action           string     `json:"action"`
	RemovedParameter string     `json:"removed_parameter,omitempty"`
	Replacement      string     `json:"replacement"`
	Description      string     `json:"description"`
}

type CapabilityStatus struct {
	Capability Capability `json:"capability"`
	Label      string     `json:"label"`
	Status     string     `json:"status"`
	Mark       string     `json:"mark"`
	Detail     string     `json:"detail"`
}

type AlternativeModel struct {
	ModelID              string       `json:"model_id"`
	Name                 string       `json:"name"`
	MissingCapabilities  []Capability `json:"missing_capabilities"`
	ContextLength        int          `json:"context_length"`
	SupportsEveryRequest bool         `json:"supports_every_request"`
}

type Plan struct {
	ID                     string             `json:"id"`
	RequestID              string             `json:"request_id"`
	CreatedAt              time.Time          `json:"created_at"`
	RegistryRevision       int64              `json:"registry_revision"`
	Model                  Model              `json:"model"`
	Selection              string             `json:"selection"`
	RequestedCapabilities  []Capability       `json:"requested_capabilities"`
	NegotiatedCapabilities []Capability       `json:"negotiated_capabilities"`
	MissingCapabilities    []Capability       `json:"missing_capabilities"`
	NegotiatedContext      int                `json:"negotiated_context"`
	RequestedContext       int                `json:"requested_context"`
	Payload                Payload            `json:"payload"`
	DegradationChain       []DegradationStep  `json:"degradation_chain"`
	Alternatives           []AlternativeModel `json:"alternatives"`
	CapabilityPanel        []CapabilityStatus `json:"capability_panel"`
	Warnings               []string           `json:"warnings,omitempty"`
}

func (p Plan) Degraded() bool {
	return len(p.MissingCapabilities) > 0
}

func formatContext(tokens int) string {
	if tokens <= 0 {
		return "未知"
	}
	if tokens%1024 == 0 {
		return fmt.Sprintf("%dk", tokens/1024)
	}
	return fmt.Sprintf("%d", tokens)
}

func contextDetail(model Capabilities, requested int) string {
	if requested <= 0 {
		return "上限 " + formatContext(model.ContextLength)
	}
	return fmt.Sprintf("上限 %s / 请求 %s", formatContext(model.ContextLength), formatContext(requested))
}

func slug(items []Capability) string {
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, string(item))
	}
	return strings.Join(parts, ",")
}
