package normalize

import (
	"encoding/json"

	"normgate/internal/canonical"
)

func init() { Register(anthropicAdapter{}) }

type anthropicAdapter struct{}

func (anthropicAdapter) Provider() string { return canonical.ProviderAnthropic }

func (anthropicAdapter) Normalize(raw json.RawMessage) (*Result, error) {
	root, err := decodeObject(raw)
	if err != nil {
		return nil, fatal(canonical.ProviderAnthropic, "$", err)
	}

	result := &Result{Response: &canonical.Response{Provider: canonical.ProviderAnthropic}}
	resp := result.Response

	if errorRaw, ok := field(root, "error"); ok {
		resp.Error = normalizeAnthropicError(errorRaw, result)
		resp.FinishReason = canonical.FinishError
		return result, nil
	}

	if typeRaw, ok := field(root, "type"); ok {
		if typeName, decodeErr := decodeString(typeRaw); decodeErr == nil && typeName == "error" {
			resp.Error = normalizeAnthropicError(raw, result)
			resp.FinishReason = canonical.FinishError
			return result, nil
		}
	}

	if modelRaw, ok := field(root, "model"); ok {
		if resp.Model, err = decodeString(modelRaw); err != nil {
			anomaly(&result.Anomalies, &resp.Anomalies, "model", "model is not a string", cloneRaw(modelRaw))
		}
	} else {
		anomaly(&result.Anomalies, &resp.Anomalies, "model", "model missing", json.RawMessage("null"))
	}
	if idRaw, ok := field(root, "id"); ok {
		if resp.ID, err = decodeString(idRaw); err != nil {
			anomaly(&result.Anomalies, &resp.Anomalies, "id", "id is not a string", cloneRaw(idRaw))
		}
	} else {
		anomaly(&result.Anomalies, &resp.Anomalies, "id", "id missing", json.RawMessage("null"))
	}

	finishRaw, ok := field(root, "stop_reason")
	if !ok {
		anomaly(&result.Anomalies, &resp.Anomalies, "stop_reason", "stop_reason missing", json.RawMessage("null"))
		resp.FinishReason = canonical.FinishUnknown
	} else {
		resp.FinishReason = mapAnthropicFinish(finishRaw, result)
	}

	contentRaw, ok := field(root, "content")
	if !ok {
		return nil, fatal(canonical.ProviderAnthropic, "content", errMissing("content"))
	}
	blocks, err := decodeArray(contentRaw)
	if err != nil {
		return nil, fatal(canonical.ProviderAnthropic, "content", err)
	}

	var pendingTools []canonical.ToolCall
	for index, blockRaw := range blocks {
		block, err := decodeObject(blockRaw)
		if err != nil {
			anomaly(&result.Anomalies, &resp.Anomalies, "content["+itoa(index)+"]", "block is not an object", cloneRaw(blockRaw))
			continue
		}
		blockTypeRaw, _ := field(block, "type")
		blockType, _ := decodeString(blockTypeRaw)
		switch blockType {
		case "text":
			message := canonical.Message{Role: "assistant"}
			if textRaw, ok := field(block, "text"); ok {
				if message.Content, err = decodeString(textRaw); err != nil {
					anomaly(&result.Anomalies, &resp.Anomalies, "content["+itoa(index)+"].text", "text is not a string", cloneRaw(textRaw))
				}
			}
			message.Citations = normalizeAnthropicCitations(block, index, result)
			resp.Messages = append(resp.Messages, message)
		case "tool_use":
			pendingTools = append(pendingTools, normalizeAnthropicToolUse(block, index, result))
		default:
			anomaly(&result.Anomalies, &resp.Anomalies, "content["+itoa(index)+"].type", "unsupported block type: "+blockType, cloneRaw(blockRaw))
		}
	}
	if len(pendingTools) > 0 {
		if len(resp.Messages) == 0 {
			resp.Messages = append(resp.Messages, canonical.Message{Role: "assistant"})
		}
		resp.Messages[0].ToolCalls = append(resp.Messages[0].ToolCalls, pendingTools...)
	}
	if len(resp.Messages) == 0 {
		return nil, fatal(canonical.ProviderAnthropic, "content", errMissing("usable content blocks"))
	}
	return result, nil
}

func normalizeAnthropicToolUse(block map[string]json.RawMessage, index int, result *Result) canonical.ToolCall {
	path := "content[" + itoa(index) + "]"
	call := canonical.ToolCall{Index: index, Arguments: json.RawMessage("null")}
	if idRaw, ok := field(block, "id"); ok {
		if value, err := decodeString(idRaw); err != nil {
			anomaly(&result.Anomalies, &result.Response.Anomalies, path+".id", "id is not a string", cloneRaw(idRaw))
		} else {
			call.ID = value
		}
	} else {
		anomaly(&result.Anomalies, &result.Response.Anomalies, path+".id", "id missing", json.RawMessage("null"))
	}
	if nameRaw, ok := field(block, "name"); ok {
		if value, err := decodeString(nameRaw); err != nil || value == "" {
			anomaly(&result.Anomalies, &result.Response.Anomalies, path+".name", "name missing or invalid", cloneRaw(nameRaw))
		} else {
			call.Name = value
		}
	} else {
		anomaly(&result.Anomalies, &result.Response.Anomalies, path+".name", "name missing", json.RawMessage("null"))
	}
	if inputRaw, ok := field(block, "input"); ok {
		call.Arguments = parseAnthropicInput(inputRaw, path+".input", result)
	} else {
		anomaly(&result.Anomalies, &result.Response.Anomalies, path+".input", "input missing", json.RawMessage("null"))
	}
	return call
}

func parseAnthropicInput(raw json.RawMessage, path string, result *Result) json.RawMessage {
	var encoded string
	if err := json.Unmarshal(raw, &encoded); err == nil {
		var parsed any
		if jsonErr := json.Unmarshal([]byte(encoded), &parsed); jsonErr != nil {
			anomaly(&result.Anomalies, &result.Response.Anomalies, path, "input string is not valid JSON: "+jsonErr.Error(), cloneRaw(raw))
			return json.RawMessage("null")
		}
		return json.RawMessage(encoded)
	}
	var structured any
	if err := json.Unmarshal(raw, &structured); err != nil {
		anomaly(&result.Anomalies, &result.Response.Anomalies, path, "input is not a JSON object or string", cloneRaw(raw))
		return json.RawMessage("null")
	}
	marshaled, err := json.Marshal(structured)
	if err != nil {
		anomaly(&result.Anomalies, &result.Response.Anomalies, path, "input cannot be re-encoded: "+err.Error(), cloneRaw(raw))
		return json.RawMessage("null")
	}
	return marshaled
}

func normalizeAnthropicCitations(block map[string]json.RawMessage, blockIndex int, result *Result) []canonical.Citation {
	raw, ok := field(block, "citations")
	if !ok {
		return nil
	}
	items, err := decodeArray(raw)
	if err != nil {
		anomaly(&result.Anomalies, &result.Response.Anomalies,
			"content["+itoa(blockIndex)+"].citations", "citations is not an array", cloneRaw(raw))
		return nil
	}
	citations := make([]canonical.Citation, 0, len(items))
	for index, itemRaw := range items {
		path := "content[" + itoa(blockIndex) + "].citations[" + itoa(index) + "]"
		item, err := decodeObject(itemRaw)
		if err != nil {
			anomaly(&result.Anomalies, &result.Response.Anomalies, path, "citation is not an object", cloneRaw(itemRaw))
			continue
		}
		citation := canonical.Citation{Index: index}
		if typeRaw, ok := field(item, "type"); ok {
			if citationType, decodeErr := decodeString(typeRaw); decodeErr != nil || citationType != "char_location" {
				anomaly(&result.Anomalies, &result.Response.Anomalies, path+".type", "unsupported citation type", cloneRaw(typeRaw))
			}
		}
		if titleRaw, ok := field(item, "document_title"); ok {
			if citation.Title, err = decodeString(titleRaw); err != nil {
				anomaly(&result.Anomalies, &result.Response.Anomalies, path+".document_title", "title is not a string", cloneRaw(titleRaw))
			}
		}
		if urlRaw, ok := field(item, "url"); ok {
			if citation.URL, err = decodeString(urlRaw); err != nil {
				anomaly(&result.Anomalies, &result.Response.Anomalies, path+".url", "url is not a string", cloneRaw(urlRaw))
			}
		}
		if snippetRaw, ok := field(item, "cited_text"); ok {
			if citation.Snippet, err = decodeString(snippetRaw); err != nil {
				anomaly(&result.Anomalies, &result.Response.Anomalies, path+".cited_text", "cited_text is not a string", cloneRaw(snippetRaw))
			}
		}
		citations = append(citations, citation)
	}
	return citations
}

func normalizeAnthropicError(raw json.RawMessage, result *Result) *canonical.Error {
	obj, err := decodeObject(raw)
	if err != nil {
		anomaly(&result.Anomalies, &result.Response.Anomalies, "error", "error is not an object", cloneRaw(raw))
		return &canonical.Error{Code: "unknown", Message: compactJSON(raw)}
	}
	payload := obj
	if innerRaw, ok := field(obj, "error"); ok {
		if inner, decodeErr := decodeObject(innerRaw); decodeErr == nil {
			payload = inner
		}
	}
	normalized := &canonical.Error{Code: "unknown"}
	if typeRaw, ok := field(payload, "type"); ok {
		if normalized.Code, err = decodeString(typeRaw); err != nil {
			anomaly(&result.Anomalies, &result.Response.Anomalies, "error.type", "type is not a string", cloneRaw(typeRaw))
		}
	}
	if messageRaw, ok := field(payload, "message"); ok {
		if normalized.Message, err = decodeString(messageRaw); err != nil {
			anomaly(&result.Anomalies, &result.Response.Anomalies, "error.message", "message is not a string", cloneRaw(messageRaw))
		}
	}
	if statusRaw, ok := field(payload, "status"); ok {
		if status, decodeErr := decodeInt(statusRaw); decodeErr == nil {
			normalized.Retryable = status == 429 || status >= 500
		}
	} else {
		normalized.Retryable = anthropicRetryable(normalized.Code)
	}
	return normalized
}

func anthropicRetryable(code string) bool {
	switch code {
	case "rate_limit_error", "overloaded_error", "api_error", "service_unavailable":
		return true
	default:
		return false
	}
}

func mapAnthropicFinish(raw json.RawMessage, result *Result) string {
	value, err := decodeString(raw)
	if err != nil {
		anomaly(&result.Anomalies, &result.Response.Anomalies, "stop_reason", "stop_reason is not a string", cloneRaw(raw))
		return canonical.FinishUnknown
	}
	switch value {
	case "end_turn":
		return canonical.FinishStop
	case "tool_use":
		return canonical.FinishToolCalls
	case "max_tokens":
		return canonical.FinishMaxTokens
	case "stop_sequence":
		return canonical.FinishStop
	default:
		anomaly(&result.Anomalies, &result.Response.Anomalies, "stop_reason", "unknown stop reason: "+value, cloneRaw(raw))
		return canonical.FinishUnknown
	}
}
