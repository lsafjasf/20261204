package capability

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

func sanitizePayload(req Request, model Model, negotiatedContext int, missing []Capability) Payload {
	maxOut := req.MaxOutputTokens
	if maxOut <= 0 {
		maxOut = defaultMaxOutputTokens
	}
	if negotiatedContext > 0 {
		capacity := negotiatedContext - tokenReserve
		if capacity < maxOut {
			maxOut = capacity
		}
		if maxOut < 64 {
			maxOut = 64
		}
	}

	payload := Payload{
		Prompt:          req.Prompt,
		Stream:          req.Stream && model.Capabilities.Streaming,
		ContextLength:   negotiatedContext,
		MaxOutputTokens: maxOut,
	}
	if len(req.Tools) > 0 && model.Capabilities.ToolCalling {
		payload.Tools = append([]Tool(nil), req.Tools...)
	}
	if req.ResponseFormat != nil && model.Capabilities.StructuredJSON {
		format := *req.ResponseFormat
		format.Schema = append([]byte(nil), req.ResponseFormat.Schema...)
		payload.ResponseFormat = &format
	}

	promptParts := []string{req.Prompt}
	if len(req.Images) > 0 {
		if model.Capabilities.Multimodal {
			payload.Images = append([]ImageInput(nil), req.Images...)
		} else {
			promptParts = append(promptParts, imageFallbackText(req.Images))
		}
	}

	overhead := 0
	for range payload.Tools {
		overhead += 64
	}
	if payload.ResponseFormat != nil {
		overhead += 80 + len(payload.ResponseFormat.Schema)/4
	}
	for range payload.Images {
		overhead += 768
	}
	available := negotiatedContext - maxOut - tokenReserve - overhead
	if available < 64 {
		available = 64
	}

	joined := strings.Join(promptParts, "\n\n")
	payload.OriginalTokens = estimateTokens(joined)
	if payload.OriginalTokens > available {
		joined = truncateToTokens(joined, available)
		payload.Truncated = true
	}
	payload.Prompt = joined
	payload.PromptTokens = estimateTokens(joined)
	return payload
}

func imageFallbackText(images []ImageInput) string {
	var builder strings.Builder
	builder.WriteString("[图片载荷已移除；仅保留文本元数据]")
	for index, image := range images {
		name := image.Name
		if name == "" {
			name = fmt.Sprintf("image-%d", index+1)
		}
		builder.WriteString(fmt.Sprintf("\n- %s: %s", name, imageDescriptor(image)))
	}
	return builder.String()
}

func imageDescriptor(image ImageInput) string {
	mediaType := image.MediaType
	if mediaType == "" {
		mediaType = "unknown"
	}
	size := "size unknown"
	if image.Width > 0 && image.Height > 0 {
		size = fmt.Sprintf("%dx%d", image.Width, image.Height)
	}
	bytes := image.Bytes
	if bytes == 0 {
		bytes = len(image.DataBase64) * 3 / 4
	}
	return fmt.Sprintf("%s, %s, %d bytes", mediaType, size, bytes)
}

func estimateTokens(text string) int {
	tokens := 0
	asciiRun := 0
	for _, value := range text {
		if value < utf8.RuneSelf && value != ' ' && value != '\n' && value != '\t' {
			asciiRun++
			if asciiRun == 4 {
				tokens++
				asciiRun = 0
			}
			continue
		}
		if asciiRun > 0 {
			tokens++
			asciiRun = 0
		}
		if value != ' ' && value != '\n' && value != '\t' {
			tokens++
		}
	}
	if asciiRun > 0 {
		tokens++
	}
	return tokens
}

func truncateToTokens(text string, limit int) string {
	if limit <= 0 || estimateTokens(text) <= limit {
		return text
	}
	runes := []rune(text)
	low, high := 0, len(runes)
	for low < high {
		mid := (low + high + 1) / 2
		if estimateTokens(string(runes[:mid])) <= limit {
			low = mid
		} else {
			high = mid - 1
		}
	}
	prefix := string(runes[:low])
	return strings.TrimRight(prefix, " \n\t") + "\n[上下文已按模型窗口截断]"
}

func buildChain(model Model, req Request, requested, missing []Capability, payload Payload) []DegradationStep {
	steps := make([]DegradationStep, 0, len(missing))
	for _, value := range missing {
		step := DegradationStep{
			Order:      len(steps) + 1,
			Capability: value,
			Label:      value.Label(),
		}
		switch value {
		case ToolCalling:
			step.Strategy = "remove_incompatible_parameter"
			step.Action = "remove_tools"
			step.RemovedParameter = "tools"
			step.Replacement = "text_only_answer"
			step.Description = "移除 tools 与 tool_choice，本地工具不会执行，模型仅以文本作答。"
		case Streaming:
			step.Strategy = "change_transport"
			step.Action = "disable_streaming"
			step.RemovedParameter = "stream"
			step.Replacement = "single_json_response"
			step.Description = "关闭 SSE 流式传输，改为一次返回完整响应。"
		case StructuredJSON:
			step.Strategy = "remove_incompatible_parameter"
			step.Action = "drop_response_format"
			step.RemovedParameter = "response_format"
			step.Replacement = "plain_text_output"
			step.Description = "移除 JSON schema/response_format，返回纯文本而不是不兼容的结构化约束。"
		case Multimodal:
			step.Strategy = "replace_payload"
			step.Action = "strip_image_payload"
			step.RemovedParameter = "images"
			step.Replacement = "image_metadata_text"
			step.Description = "移除图片二进制，仅把文件名、MIME、尺寸与字节数作为文本元数据加入提示词。"
		case ContextLength:
			step.Strategy = "fit_context_window"
			step.Action = "truncate_context"
			step.RemovedParameter = "context_length"
			step.Replacement = "model_context_window"
			if payload.Truncated {
				step.Description = fmt.Sprintf("请求上下文超出模型 %s 上限；提示词已从约 %d token 截断到 %d token。",
					formatContext(model.Capabilities.ContextLength), payload.OriginalTokens, payload.PromptTokens)
			} else {
				step.Description = fmt.Sprintf("请求的上下文长度超过模型 %s 上限；协商窗口收敛到模型上限，本次提示词无需截断。",
					formatContext(model.Capabilities.ContextLength))
			}
		}
		steps = append(steps, step)
	}
	return steps
}

func buildWarnings(missing []Capability, payload Payload) []string {
	if len(missing) == 0 {
		return nil
	}
	warnings := []string{
		fmt.Sprintf("检测到 %d 项能力缺失；已按降级链移除不兼容参数后执行。", len(missing)),
	}
	if payload.Truncated {
		warnings = append(warnings, "提示词因上下文窗口限制被截断。")
	}
	return warnings
}

func buildPanel(req Request, model Model, requested, missing []Capability) []CapabilityStatus {
	requestedSet := make(map[Capability]bool, len(requested))
	for _, value := range requested {
		requestedSet[value] = true
	}
	missingSet := make(map[Capability]bool, len(missing))
	for _, value := range missing {
		missingSet[value] = true
	}

	panel := make([]CapabilityStatus, 0, len(orderedCapabilities))
	for _, value := range orderedCapabilities {
		status := CapabilityStatus{
			Capability: value,
			Label:      value.Label(),
			Status:     "not_requested",
			Mark:       "—",
			Detail:     "本次请求未要求",
		}
		if requestedSet[value] {
			if missingSet[value] {
				status.Status = "missing"
				status.Mark = "✗"
				status.Detail = "已按降级链处理"
			} else {
				status.Status = "available"
				status.Mark = "✓"
				status.Detail = "已协商并在执行中使用"
			}
		}
		if value == ContextLength {
			status.Detail = contextDetail(model.Capabilities, req.ContextLength)
			if requestedSet[value] && !missingSet[value] {
				status.Detail = fmt.Sprintf("协商窗口 %s；模型上限 %s",
					formatContext(minContext(req.ContextLength, model.Capabilities.ContextLength)),
					formatContext(model.Capabilities.ContextLength))
			}
		}
		panel = append(panel, status)
	}
	return panel
}

func minContext(requested, model int) int {
	if requested <= 0 {
		return model
	}
	if requested < model {
		return requested
	}
	return model
}

func alternativesFor(models []Model, selectedID string, requested []Capability, requestedContext int) []AlternativeModel {
	alternatives := make([]AlternativeModel, 0, len(models))
	for _, model := range models {
		if model.ID == selectedID {
			continue
		}
		missing := missingForModel(model.Capabilities, requested, requestedContext)
		alternatives = append(alternatives, AlternativeModel{
			ModelID:              model.ID,
			Name:                 model.Name,
			MissingCapabilities:  missing,
			ContextLength:        model.Capabilities.ContextLength,
			SupportsEveryRequest: len(missing) == 0,
		})
	}
	sort.SliceStable(alternatives, func(i, j int) bool {
		if len(alternatives[i].MissingCapabilities) != len(alternatives[j].MissingCapabilities) {
			return len(alternatives[i].MissingCapabilities) < len(alternatives[j].MissingCapabilities)
		}
		if alternatives[i].ContextLength != alternatives[j].ContextLength {
			return alternatives[i].ContextLength > alternatives[j].ContextLength
		}
		return alternatives[i].ModelID < alternatives[j].ModelID
	})
	if len(alternatives) > 3 {
		alternatives = alternatives[:3]
	}
	return alternatives
}

func missingForModel(caps Capabilities, requested []Capability, requestedContext int) []Capability {
	missing := make([]Capability, 0)
	for _, value := range requested {
		if value == ContextLength {
			if requestedContext > caps.ContextLength {
				missing = append(missing, value)
			}
			continue
		}
		if !caps.Supports(value) {
			missing = append(missing, value)
		}
	}
	return missing
}

func hasCapability(items []Capability, value Capability) bool {
	for _, item := range items {
		if item == value {
			return true
		}
	}
	return false
}
