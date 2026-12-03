package engine

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"strings"

	"capabilityrouter/internal/capability"
	"capabilityrouter/internal/provider"
	"capabilityrouter/internal/toolbox"
)

const (
	maxToolRounds = 4
	maxImageBytes = 8 << 20
)

type ToolTrace struct {
	Call    provider.ToolCall `json:"call"`
	Result  string            `json:"result"`
	IsError bool              `json:"is_error"`
}

type Result struct {
	Provider         string          `json:"provider"`
	ModelID          string          `json:"model_id"`
	Text             string          `json:"text"`
	Structured       json.RawMessage `json:"structured,omitempty"`
	ToolCalls        []ToolTrace     `json:"tool_calls"`
	FinishReason     string          `json:"finish_reason"`
	Streamed         bool            `json:"streamed"`
	ImagesAccepted   int             `json:"images_accepted"`
	PromptTokens     int             `json:"prompt_tokens"`
	CompletionTokens int             `json:"completion_tokens"`
}

type Engine struct {
	vendor provider.Vendor
}

func New(vendor provider.Vendor) *Engine {
	return &Engine{vendor: vendor}
}

func (e *Engine) Run(ctx context.Context, plan capability.Plan) (Result, error) {
	images, err := prepareImages(plan.Payload.Images)
	if err != nil {
		return Result{}, err
	}
	request := e.request(plan, images)
	traces := make([]ToolTrace, 0)
	toolResults := make([]provider.ToolResult, 0)

	var response provider.CompletionResponse
	for round := 0; round < maxToolRounds; round++ {
		request.ToolResults = toolResults
		response, err = e.vendor.Complete(ctx, request)
		if err != nil {
			return Result{}, err
		}
		if len(response.ToolCalls) == 0 {
			break
		}
		for _, call := range response.ToolCalls {
			result, callErr := executeTool(call)
			trace := ToolTrace{
				Call:    call,
				Result:  result,
				IsError: callErr != nil,
			}
			traces = append(traces, trace)
			content := result
			if callErr != nil {
				content = callErr.Error()
			}
			toolResults = append(toolResults, provider.ToolResult{
				CallID:  call.ID,
				Name:    call.Name,
				Content: content,
				IsError: callErr != nil,
			})
		}
	}
	if len(response.ToolCalls) > 0 {
		return Result{}, errors.New("tool call limit exceeded")
	}
	return finalize(e.vendor.Name(), plan, response, traces, images, false)
}

func (e *Engine) Stream(ctx context.Context, plan capability.Plan, emit func(provider.StreamEvent) error) (Result, error) {
	images, err := prepareImages(plan.Payload.Images)
	if err != nil {
		return Result{}, err
	}
	request := e.request(plan, images)
	traces := make([]ToolTrace, 0)
	toolResults := make([]provider.ToolResult, 0)

	if len(request.Tools) > 0 {
		response, err := e.vendor.Complete(ctx, request)
		if err != nil {
			return Result{}, err
		}
		for _, call := range response.ToolCalls {
			result, callErr := executeTool(call)
			trace := ToolTrace{Call: call, Result: result, IsError: callErr != nil}
			traces = append(traces, trace)
			content := result
			if callErr != nil {
				content = callErr.Error()
			}
			toolResults = append(toolResults, provider.ToolResult{
				CallID: call.ID, Name: call.Name, Content: content, IsError: callErr != nil,
			})
		}
	}
	request.ToolResults = toolResults
	request.Stream = true

	events, errs := e.vendor.Stream(ctx, request)
	var builder strings.Builder
	done := false
	for events != nil || errs != nil {
		select {
		case <-ctx.Done():
			return Result{}, ctx.Err()
		case event, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			if event.Text != "" {
				builder.WriteString(event.Text)
			}
			if event.Done {
				done = true
			}
			if err := emit(event); err != nil {
				return Result{}, err
			}
		case streamErr, ok := <-errs:
			if !ok {
				errs = nil
				continue
			}
			if streamErr != nil {
				return Result{}, streamErr
			}
		}
	}
	if !done {
		return Result{}, errors.New("stream ended without done event")
	}
	response := provider.CompletionResponse{
		Text:         builder.String(),
		FinishReason: "stop",
		InputTokens:  estimatePromptTokens(plan.Payload.Prompt),
		OutputTokens: estimatePromptTokens(builder.String()),
	}
	return finalize(e.vendor.Name(), plan, response, traces, images, true)
}

func (e *Engine) request(plan capability.Plan, images []capability.ImageInput) provider.CompletionRequest {
	return provider.CompletionRequest{
		ModelID:         plan.Model.ID,
		Prompt:          plan.Payload.Prompt,
		Tools:           append([]capability.Tool(nil), plan.Payload.Tools...),
		Images:          images,
		Structured:      plan.Payload.ResponseFormat,
		ContextLength:   plan.NegotiatedContext,
		MaxOutputTokens: plan.Payload.MaxOutputTokens,
	}
}

func executeTool(call provider.ToolCall) (string, error) {
	result, err := toolbox.Execute(call.Name, json.RawMessage(call.Arguments))
	if err != nil {
		raw, _ := json.Marshal(map[string]string{"error": err.Error()})
		return string(raw), err
	}
	return result, nil
}

func finalize(vendorName string, plan capability.Plan, response provider.CompletionResponse, traces []ToolTrace, images []capability.ImageInput, streamed bool) (Result, error) {
	result := Result{
		Provider:         vendorName,
		ModelID:          plan.Model.ID,
		Text:             response.Text,
		ToolCalls:        traces,
		FinishReason:     response.FinishReason,
		Streamed:         streamed,
		ImagesAccepted:   len(images),
		PromptTokens:     response.InputTokens,
		CompletionTokens: response.OutputTokens,
	}
	if response.FinishReason == "" {
		result.FinishReason = "stop"
	}
	if plan.Payload.ResponseFormat != nil {
		if !json.Valid([]byte(response.Text)) {
			return Result{}, fmt.Errorf("model returned invalid structured JSON for schema %q", plan.Payload.ResponseFormat.Type)
		}
		result.Structured = json.RawMessage(response.Text)
	}
	return result, nil
}

func prepareImages(images []capability.ImageInput) ([]capability.ImageInput, error) {
	prepared := make([]capability.ImageInput, 0, len(images))
	for index, input := range images {
		item := input
		if input.DataBase64 == "" {
			prepared = append(prepared, item)
			continue
		}
		data, err := base64.StdEncoding.DecodeString(input.DataBase64)
		if err != nil {
			return nil, fmt.Errorf("image %d: invalid base64: %w", index+1, err)
		}
		if len(data) > maxImageBytes {
			return nil, fmt.Errorf("image %d exceeds 8 MiB limit", index+1)
		}
		config, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("image %d: unsupported or corrupt image: %w", index+1, err)
		}
		item.Width = config.Width
		item.Height = config.Height
		item.Bytes = len(data)
		if item.MediaType == "" {
			item.MediaType = "image/" + format
		}
		prepared = append(prepared, item)
	}
	return prepared, nil
}

func estimatePromptTokens(text string) int {
	return maxInt(1, len([]rune(text))/2)
}

func maxInt(left, right int) int {
	if left > right {
		return left
	}
	return right
}
