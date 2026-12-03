package normalize

import (
	"encoding/json"

	"normgate/internal/canonical"
)

func init() { Register(openaiAdapter{}) }

type openaiAdapter struct{}

func (openaiAdapter) Provider() string { return canonical.ProviderOpenAI }

func (openaiAdapter) Normalize(raw json.RawMessage) (*Result, error) {
	root, err := decodeObject(raw)
	if err != nil {
		return nil, fatal(canonical.ProviderOpenAI, "$", err)
	}

	result := &Result{Response: &canonical.Response{Provider: canonical.ProviderOpenAI}}
	resp := result.Response

	if errorRaw, ok := field(root, "error"); ok {
		resp.Error = normalizeOpenAIError(errorRaw, result)
		resp.FinishReason = canonical.FinishError
		return result, nil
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

	choicesRaw, ok := field(root, "choices")
	if !ok {
		return nil, fatal(canonical.ProviderOpenAI, "choices", errMissing("choices"))
	}
	choices, err := decodeArray(choicesRaw)
	if err != nil {
		return nil, fatal(canonical.ProviderOpenAI, "choices", err)
	}

	resp.FinishReason = canonical.FinishUnknown
	for index, choiceRaw := range choices {
		choice, err := decodeObject(choiceRaw)
		if err != nil {
			return nil, fatal(canonical.ProviderOpenAI, "choices[]", err)
		}
		if finishRaw, ok := field(choice, "finish_reason"); ok {
			resp.FinishReason = mapOpenAIFinish(finishRaw, result)
		}
		messageRaw, ok := field(choice, "message")
		if !ok {
			anomaly(&result.Anomalies, &resp.Anomalies,
				"choices["+itoa(index)+"].message", "message missing", cloneRaw(choiceRaw))
			continue
		}
		message, err := normalizeOpenAIMessage(messageRaw, index, result)
		if err != nil {
			return nil, fatal(canonical.ProviderOpenAI, "choices[].message", err)
		}
		resp.Messages = append(resp.Messages, message)
	}
	if len(resp.Messages) == 0 {
		return nil, fatal(canonical.ProviderOpenAI, "choices", errMissing("usable messages"))
	}
	return result, nil
}

func normalizeOpenAIMessage(raw json.RawMessage, choiceIndex int, result *Result) (canonical.Message, error) {
	obj, err := decodeObject(raw)
	if err != nil {
		return canonical.Message{}, err
	}
	message := canonical.Message{Role: "assistant"}
	if roleRaw, ok := field(obj, "role"); ok {
		if message.Role, err = decodeString(roleRaw); err != nil {
			anomaly(&result.Anomalies, &result.Response.Anomalies,
				"choices["+itoa(choiceIndex)+"].message.role", "role is not a string", cloneRaw(roleRaw))
			message.Role = "assistant"
		}
	}
	if contentRaw, ok := field(obj, "content"); ok {
		if message.Content, err = decodeString(contentRaw); err != nil {
			anomaly(&result.Anomalies, &result.Response.Anomalies,
				"choices["+itoa(choiceIndex)+"].message.content", "content is not a string", cloneRaw(contentRaw))
		}
	}
	if callsRaw, ok := field(obj, "tool_calls"); ok {
		message.ToolCalls = normalizeOpenAIToolCalls(callsRaw, choiceIndex, result)
	}
	if annotationsRaw, ok := field(obj, "annotations"); ok {
		message.Citations = normalizeOpenAIAnnotations(annotationsRaw, choiceIndex, result)
	}
	return message, nil
}

func normalizeOpenAIToolCalls(raw json.RawMessage, choiceIndex int, result *Result) []canonical.ToolCall {
	items, err := decodeArray(raw)
	if err != nil {
		anomaly(&result.Anomalies, &result.Response.Anomalies,
			"choices["+itoa(choiceIndex)+"].message.tool_calls", "tool_calls is not an array", cloneRaw(raw))
		return nil
	}
	calls := make([]canonical.ToolCall, 0, len(items))
	for index, itemRaw := range items {
		path := "choices[" + itoa(choiceIndex) + "].message.tool_calls[" + itoa(index) + "]"
		item, err := decodeObject(itemRaw)
		if err != nil {
			anomaly(&result.Anomalies, &result.Response.Anomalies, path, "tool call is not an object", cloneRaw(itemRaw))
			continue
		}
		call := canonical.ToolCall{Index: index, Arguments: json.RawMessage("null")}
		if idRaw, ok := field(item, "id"); ok {
			if call.ID, err = decodeString(idRaw); err != nil {
				anomaly(&result.Anomalies, &result.Response.Anomalies, path+".id", "id is not a string", cloneRaw(idRaw))
			}
		} else {
			anomaly(&result.Anomalies, &result.Response.Anomalies, path+".id", "id missing", json.RawMessage("null"))
		}
		if functionRaw, ok := field(item, "function"); ok {
			function, err := decodeObject(functionRaw)
			if err != nil {
				anomaly(&result.Anomalies, &result.Response.Anomalies, path+".function", "function is not an object", cloneRaw(functionRaw))
			} else {
				if nameRaw, ok := field(function, "name"); ok {
					if call.Name, err = decodeString(nameRaw); err != nil || call.Name == "" {
						anomaly(&result.Anomalies, &result.Response.Anomalies, path+".function.name", "name missing or invalid", cloneRaw(nameRaw))
					}
				} else {
					anomaly(&result.Anomalies, &result.Response.Anomalies, path+".function.name", "name missing", json.RawMessage("null"))
				}
				if argsRaw, ok := field(function, "arguments"); ok {
					call.Arguments = parseToolArguments(argsRaw, path+".function.arguments", result)
				} else {
					anomaly(&result.Anomalies, &result.Response.Anomalies, path+".function.arguments", "arguments missing", json.RawMessage("null"))
				}
			}
		} else {
			anomaly(&result.Anomalies, &result.Response.Anomalies, path+".function", "function missing", json.RawMessage("null"))
		}
		calls = append(calls, call)
	}
	return calls
}

func parseToolArguments(raw json.RawMessage, path string, result *Result) json.RawMessage {
	var encoded string
	if err := json.Unmarshal(raw, &encoded); err != nil {
		anomaly(&result.Anomalies, &result.Response.Anomalies, path, "arguments is not a JSON-encoded string", cloneRaw(raw))
		return json.RawMessage("null")
	}
	var parsed any
	if err := json.Unmarshal([]byte(encoded), &parsed); err != nil {
		anomaly(&result.Anomalies, &result.Response.Anomalies, path, "arguments are not valid JSON: "+err.Error(), cloneRaw(raw))
		return json.RawMessage("null")
	}
	return json.RawMessage(encoded)
}

func normalizeOpenAIAnnotations(raw json.RawMessage, choiceIndex int, result *Result) []canonical.Citation {
	items, err := decodeArray(raw)
	if err != nil {
		anomaly(&result.Anomalies, &result.Response.Anomalies,
			"choices["+itoa(choiceIndex)+"].message.annotations", "annotations is not an array", cloneRaw(raw))
		return nil
	}
	citations := make([]canonical.Citation, 0, len(items))
	for index, itemRaw := range items {
		path := "choices[" + itoa(choiceIndex) + "].message.annotations[" + itoa(index) + "]"
		item, err := decodeObject(itemRaw)
		if err != nil {
			anomaly(&result.Anomalies, &result.Response.Anomalies, path, "annotation is not an object", cloneRaw(itemRaw))
			continue
		}
		typeRaw, _ := field(item, "type")
		annotationType, _ := decodeString(typeRaw)
		if annotationType != "url_citation" {
			anomaly(&result.Anomalies, &result.Response.Anomalies, path, "unsupported annotation type: "+annotationType, cloneRaw(itemRaw))
			continue
		}
		citationRaw, ok := field(item, "url_citation")
		if !ok {
			anomaly(&result.Anomalies, &result.Response.Anomalies, path, "url_citation payload missing", cloneRaw(itemRaw))
			continue
		}
		citation, err := decodeObject(citationRaw)
		if err != nil {
			anomaly(&result.Anomalies, &result.Response.Anomalies, path, "url_citation is not an object", cloneRaw(citationRaw))
			continue
		}
		normalized := canonical.Citation{Index: index}
		if titleRaw, ok := field(citation, "title"); ok {
			if normalized.Title, err = decodeString(titleRaw); err != nil {
				anomaly(&result.Anomalies, &result.Response.Anomalies, path+".title", "title is not a string", cloneRaw(titleRaw))
			}
		}
		if urlRaw, ok := field(citation, "url"); ok {
			if normalized.URL, err = decodeString(urlRaw); err != nil {
				anomaly(&result.Anomalies, &result.Response.Anomalies, path+".url", "url is not a string", cloneRaw(urlRaw))
			}
		}
		if snippetRaw, ok := field(citation, "snippet"); ok {
			if normalized.Snippet, err = decodeString(snippetRaw); err != nil {
				anomaly(&result.Anomalies, &result.Response.Anomalies, path+".snippet", "snippet is not a string", cloneRaw(snippetRaw))
			}
		}
		citations = append(citations, normalized)
	}
	return citations
}

func normalizeOpenAIError(raw json.RawMessage, result *Result) *canonical.Error {
	obj, err := decodeObject(raw)
	if err != nil {
		anomaly(&result.Anomalies, &result.Response.Anomalies, "error", "error is not an object", cloneRaw(raw))
		return &canonical.Error{Code: "unknown", Message: compactJSON(raw), Retryable: false}
	}
	normalized := &canonical.Error{}
	if messageRaw, ok := field(obj, "message"); ok {
		if normalized.Message, err = decodeString(messageRaw); err != nil {
			anomaly(&result.Anomalies, &result.Response.Anomalies, "error.message", "message is not a string", cloneRaw(messageRaw))
		}
	}
	if codeRaw, ok := field(obj, "code"); ok {
		if normalized.Code, err = decodeString(codeRaw); err != nil {
			anomaly(&result.Anomalies, &result.Response.Anomalies, "error.code", "code is not a string", cloneRaw(codeRaw))
			normalized.Code = "unknown"
		}
	} else if typeRaw, ok := field(obj, "type"); ok {
		if normalized.Code, err = decodeString(typeRaw); err != nil {
			anomaly(&result.Anomalies, &result.Response.Anomalies, "error.type", "type is not a string", cloneRaw(typeRaw))
			normalized.Code = "unknown"
		}
	} else {
		normalized.Code = "unknown"
	}
	normalized.Retryable = openAIRetryable(normalized.Code)
	return normalized
}

func openAIRetryable(code string) bool {
	switch code {
	case "rate_limit_exceeded", "overloaded", "service_unavailable", "timeout", "api_error":
		return true
	default:
		return false
	}
}

func mapOpenAIFinish(raw json.RawMessage, result *Result) string {
	value, err := decodeString(raw)
	if err != nil {
		anomaly(&result.Anomalies, &result.Response.Anomalies, "finish_reason", "finish_reason is not a string", cloneRaw(raw))
		return canonical.FinishUnknown
	}
	switch value {
	case "stop":
		return canonical.FinishStop
	case "tool_calls":
		return canonical.FinishToolCalls
	case "length":
		return canonical.FinishMaxTokens
	case "content_filter":
		return canonical.FinishSafety
	default:
		anomaly(&result.Anomalies, &result.Response.Anomalies, "finish_reason", "unknown finish reason: "+value, cloneRaw(raw))
		return canonical.FinishUnknown
	}
}
