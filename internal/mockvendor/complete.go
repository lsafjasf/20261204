package mockvendor

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"capabilityrouter/internal/capability"
	"capabilityrouter/internal/provider"
)

func (m *Mock) Complete(ctx context.Context, req provider.CompletionRequest) (provider.CompletionResponse, error) {
	select {
	case <-ctx.Done():
		return provider.CompletionResponse{}, ctx.Err()
	default:
	}
	if req.Stream {
		return provider.CompletionResponse{}, fmt.Errorf("%w: stream requires Stream", provider.ErrIncompatibleParameter)
	}
	_, caps, err := m.model(req.ModelID)
	if err != nil {
		return provider.CompletionResponse{}, err
	}
	if err := validateRequest(req, caps); err != nil {
		return provider.CompletionResponse{}, err
	}
	return generate(req), nil
}

func (m *Mock) Stream(ctx context.Context, req provider.CompletionRequest) (<-chan provider.StreamEvent, <-chan error) {
	events := make(chan provider.StreamEvent, 32)
	errs := make(chan error, 1)
	req.Stream = true

	go func() {
		defer close(events)
		defer close(errs)
		_, caps, err := m.model(req.ModelID)
		if err != nil {
			errs <- err
			return
		}
		if err := validateRequest(req, caps); err != nil {
			errs <- err
			return
		}
		response := generate(req)
		if len(response.ToolCalls) > 0 {
			errs <- fmt.Errorf("mock stream cannot resolve tool calls; use the completion loop")
			return
		}
		for _, chunk := range chunkText(response.Text, 24) {
			select {
			case <-ctx.Done():
				errs <- ctx.Err()
				return
			case events <- provider.StreamEvent{Text: chunk}:
			}
		}
		select {
		case <-ctx.Done():
			errs <- ctx.Err()
		case events <- provider.StreamEvent{Done: true}:
		}
	}()
	return events, errs
}

func generate(req provider.CompletionRequest) provider.CompletionResponse {
	inputTokens := estimateTokens(req.Prompt)
	if len(req.Tools) > 0 && len(req.ToolResults) == 0 {
		if call, ok := mockToolCall(req); ok {
			return provider.CompletionResponse{
				ToolCalls:    []provider.ToolCall{call},
				FinishReason: "tool_calls",
				InputTokens:  inputTokens,
			}
		}
	}

	answer := mockAnswer(req)
	text := answer
	if req.Structured != nil {
		output := map[string]any{
			"answer":       answer,
			"model":        req.ModelID,
			"mock":         true,
			"tool_results": req.ToolResults,
			"image_count":  len(req.Images),
		}
		raw, _ := json.Marshal(output)
		text = string(raw)
	}
	return provider.CompletionResponse{
		Text:         text,
		FinishReason: "stop",
		InputTokens:  inputTokens,
		OutputTokens: estimateTokens(text),
	}
}

func mockToolCall(req provider.CompletionRequest) (provider.ToolCall, bool) {
	callID := fmt.Sprintf("call_%d", len(req.ToolResults)+1)
	if hasTool(req.Tools, "calculator") {
		if expression := arithmeticExpression(req.Prompt); expression != "" {
			args, _ := json.Marshal(map[string]string{"expression": expression})
			return provider.ToolCall{ID: callID, Name: "calculator", Arguments: string(args)}, true
		}
	}
	if hasTool(req.Tools, "word_count") {
		args, _ := json.Marshal(map[string]string{"text": req.Prompt})
		return provider.ToolCall{ID: callID, Name: "word_count", Arguments: string(args)}, true
	}
	return provider.ToolCall{}, false
}

func mockAnswer(req provider.CompletionRequest) string {
	var parts []string
	if len(req.Images) > 0 {
		descriptions := make([]string, 0, len(req.Images))
		for _, image := range req.Images {
			dimensions := "尺寸未知"
			if image.Width > 0 && image.Height > 0 {
				dimensions = fmt.Sprintf("%dx%d", image.Width, image.Height)
			}
			descriptions = append(descriptions, fmt.Sprintf("%s (%s)", image.Name, dimensions))
		}
		parts = append(parts, fmt.Sprintf("本地 mock 多模态通道接收了 %d 张图片：%s。",
			len(req.Images), strings.Join(descriptions, "、")))
	}
	if len(req.ToolResults) > 0 {
		results := make([]string, 0, len(req.ToolResults))
		for _, result := range req.ToolResults {
			content := truncateRunes(result.Content, 180)
			results = append(results, fmt.Sprintf("%s => %s", result.Name, content))
		}
		parts = append(parts, "本地标准库工具执行完成："+strings.Join(results, "；")+"。")
	}
	prompt := strings.TrimSpace(req.Prompt)
	if prompt != "" {
		parts = append(parts, "针对请求“"+truncateRunes(prompt, 120)+"”，这是由本地 mock 供应商生成的离线响应。")
	}
	if len(parts) == 0 {
		parts = append(parts, "本地 mock 供应商已完成请求。")
	}
	return strings.Join(parts, " ")
}

func hasTool(tools []capability.Tool, name string) bool {
	for _, tool := range tools {
		if tool.Function.Name == name {
			return true
		}
	}
	return false
}

func arithmeticExpression(prompt string) string {
	match := arithmeticRE.FindString(prompt)
	return strings.TrimSpace(match)
}

func chunkText(text string, size int) []string {
	if text == "" {
		return nil
	}
	runes := []rune(text)
	chunks := make([]string, 0, (len(runes)+size-1)/size)
	for start := 0; start < len(runes); start += size {
		end := start + size
		if end > len(runes) {
			end = len(runes)
		}
		chunks = append(chunks, string(runes[start:end]))
	}
	return chunks
}

func truncateRunes(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	runes := []rune(text)
	return string(runes[:limit]) + "…"
}

func estimateTokens(text string) int {
	runes := 0
	ascii := 0
	for _, value := range text {
		if value < utf8.RuneSelf && value != ' ' && value != '\n' && value != '\t' {
			ascii++
			if ascii == 4 {
				runes++
				ascii = 0
			}
			continue
		}
		if ascii > 0 {
			runes++
			ascii = 0
		}
		if value != ' ' && value != '\n' && value != '\t' {
			runes++
		}
	}
	if ascii > 0 {
		runes++
	}
	return runes
}
