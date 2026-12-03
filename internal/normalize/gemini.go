package normalize

import (
	"encoding/json"

	"normgate/internal/canonical"
)

func init() { Register(geminiAdapter{}) }

type geminiAdapter struct{}

func (geminiAdapter) Provider() string { return canonical.ProviderGemini }

func (geminiAdapter) Normalize(raw json.RawMessage) (*Result, error) {
	root, err := decodeObject(raw)
	if err != nil {
		return nil, fatal(canonical.ProviderGemini, "$", err)
	}

	result := &Result{Response: &canonical.Response{Provider: canonical.ProviderGemini}}
	resp := result.Response

	if errorRaw, ok := field(root, "error"); ok {
		resp.Error = normalizeGeminiError(errorRaw, result)
		resp.FinishReason = canonical.FinishError
		return result, nil
	}

	if versionRaw, ok := field(root, "modelVersion"); ok {
		if resp.Model, err = decodeString(versionRaw); err != nil {
			anomaly(&result.Anomalies, &resp.Anomalies, "modelVersion", "modelVersion is not a string", cloneRaw(versionRaw))
		}
	} else if modelRaw, ok := field(root, "model"); ok {
		if resp.Model, err = decodeString(modelRaw); err != nil {
			anomaly(&result.Anomalies, &resp.Anomalies, "model", "model is not a string", cloneRaw(modelRaw))
		}
	} else {
		anomaly(&result.Anomalies, &resp.Anomalies, "modelVersion", "model missing", json.RawMessage("null"))
	}
	if idRaw, ok := field(root, "responseId"); ok {
		if resp.ID, err = decodeString(idRaw); err != nil {
			anomaly(&result.Anomalies, &resp.Anomalies, "responseId", "responseId is not a string", cloneRaw(idRaw))
		}
	}

	candidatesRaw, ok := field(root, "candidates")
	if !ok {
		return nil, fatal(canonical.ProviderGemini, "candidates", errMissing("candidates"))
	}
	candidates, err := decodeArray(candidatesRaw)
	if err != nil {
		return nil, fatal(canonical.ProviderGemini, "candidates", err)
	}

	resp.FinishReason = canonical.FinishUnknown
	for index, candidateRaw := range candidates {
		candidate, err := decodeObject(candidateRaw)
		if err != nil {
			return nil, fatal(canonical.ProviderGemini, "candidates[]", err)
		}
		if finishRaw, ok := field(candidate, "finishReason"); ok {
			resp.FinishReason = mapGeminiFinish(finishRaw, result)
		}
		contentRaw, ok := field(candidate, "content")
		if !ok {
			anomaly(&result.Anomalies, &resp.Anomalies, "candidates["+itoa(index)+"].content", "content missing", cloneRaw(candidateRaw))
			continue
		}
		message, err := normalizeGeminiContent(contentRaw, index, result)
		if err != nil {
			return nil, fatal(canonical.ProviderGemini, "candidates[].content", err)
		}
		resp.Messages = append(resp.Messages, message)
	}
	if citations := normalizeGeminiGrounding(root, result); citations != nil {
		if len(resp.Messages) == 0 {
			resp.Messages = append(resp.Messages, canonical.Message{Role: "assistant"})
		}
		resp.Messages[0].Citations = append(resp.Messages[0].Citations, citations...)
	}
	if len(resp.Messages) == 0 {
		return nil, fatal(canonical.ProviderGemini, "candidates", errMissing("usable candidates"))
	}
	return result, nil
}

func normalizeGeminiContent(raw json.RawMessage, candidateIndex int, result *Result) (canonical.Message, error) {
	content, err := decodeObject(raw)
	if err != nil {
		return canonical.Message{}, err
	}
	message := canonical.Message{Role: "model"}
	if roleRaw, ok := field(content, "role"); ok {
		if message.Role, err = decodeString(roleRaw); err != nil {
			anomaly(&result.Anomalies, &result.Response.Anomalies,
				"candidates["+itoa(candidateIndex)+"].content.role", "role is not a string", cloneRaw(roleRaw))
			message.Role = "model"
		}
	}
	partsRaw, ok := field(content, "parts")
	if !ok {
		anomaly(&result.Anomalies, &result.Response.Anomalies,
			"candidates["+itoa(candidateIndex)+"].content.parts", "parts missing", cloneRaw(raw))
		return message, nil
	}
	parts, err := decodeArray(partsRaw)
	if err != nil {
		anomaly(&result.Anomalies, &result.Response.Anomalies,
			"candidates["+itoa(candidateIndex)+"].content.parts", "parts is not an array", cloneRaw(partsRaw))
		return message, nil
	}
	for index, partRaw := range parts {
		path := "candidates[" + itoa(candidateIndex) + "].content.parts[" + itoa(index) + "]"
		part, err := decodeObject(partRaw)
		if err != nil {
			anomaly(&result.Anomalies, &result.Response.Anomalies, path, "part is not an object", cloneRaw(partRaw))
			continue
		}
		if textRaw, ok := field(part, "text"); ok {
			text, decodeErr := decodeString(textRaw)
			if decodeErr != nil {
				anomaly(&result.Anomalies, &result.Response.Anomalies, path+".text", "text is not a string", cloneRaw(textRaw))
				continue
			}
			if message.Content != "" {
				message.Content += "\n"
			}
			message.Content += text
			continue
		}
		if callRaw, ok := field(part, "functionCall"); ok {
			message.ToolCalls = append(message.ToolCalls,
				normalizeGeminiFunctionCall(callRaw, path, len(message.ToolCalls), result))
			continue
		}
		anomaly(&result.Anomalies, &result.Response.Anomalies, path, "unsupported part type", cloneRaw(partRaw))
	}
	return message, nil
}

func normalizeGeminiFunctionCall(raw json.RawMessage, path string, callIndex int, result *Result) canonical.ToolCall {
	call := canonical.ToolCall{Index: callIndex, Arguments: json.RawMessage("null")}
	obj, err := decodeObject(raw)
	if err != nil {
		anomaly(&result.Anomalies, &result.Response.Anomalies, path+".functionCall", "functionCall is not an object", cloneRaw(raw))
		return call
	}
	if idRaw, ok := field(obj, "id"); ok {
		if call.ID, err = decodeString(idRaw); err != nil {
			anomaly(&result.Anomalies, &result.Response.Anomalies, path+".functionCall.id", "id is not a string", cloneRaw(idRaw))
		}
	} else {
		anomaly(&result.Anomalies, &result.Response.Anomalies, path+".functionCall.id", "id missing; generated placeholder", json.RawMessage("null"))
		call.ID = "gemini-call-" + itoa(len(result.Response.Messages))
	}
	if nameRaw, ok := field(obj, "name"); ok {
		if call.Name, err = decodeString(nameRaw); err != nil || call.Name == "" {
			anomaly(&result.Anomalies, &result.Response.Anomalies, path+".functionCall.name", "name missing or invalid", cloneRaw(nameRaw))
		}
	} else {
		anomaly(&result.Anomalies, &result.Response.Anomalies, path+".functionCall.name", "name missing", json.RawMessage("null"))
	}
	if argsRaw, ok := field(obj, "args"); ok {
		marshaled, marshalErr := json.Marshal(argsRaw)
		if marshalErr != nil {
			anomaly(&result.Anomalies, &result.Response.Anomalies, path+".functionCall.args", "args cannot be encoded: "+marshalErr.Error(), cloneRaw(argsRaw))
		} else {
			var parsed any
			if jsonErr := json.Unmarshal(marshaled, &parsed); jsonErr != nil {
				anomaly(&result.Anomalies, &result.Response.Anomalies, path+".functionCall.args", "args are not valid JSON: "+jsonErr.Error(), cloneRaw(argsRaw))
			} else {
				call.Arguments = marshaled
			}
		}
	} else {
		anomaly(&result.Anomalies, &result.Response.Anomalies, path+".functionCall.args", "args missing", json.RawMessage("null"))
	}
	return call
}

func normalizeGeminiGrounding(root map[string]json.RawMessage, result *Result) []canonical.Citation {
	metadataRaw, ok := field(root, "groundingMetadata")
	if !ok {
		return nil
	}
	metadata, err := decodeObject(metadataRaw)
	if err != nil {
		anomaly(&result.Anomalies, &result.Response.Anomalies, "groundingMetadata", "groundingMetadata is not an object", cloneRaw(metadataRaw))
		return nil
	}
	chunksRaw, ok := field(metadata, "groundingChunks")
	if !ok {
		return nil
	}
	chunks, err := decodeArray(chunksRaw)
	if err != nil {
		anomaly(&result.Anomalies, &result.Response.Anomalies, "groundingMetadata.groundingChunks", "groundingChunks is not an array", cloneRaw(chunksRaw))
		return nil
	}
	citations := make([]canonical.Citation, 0, len(chunks))
	for index, chunkRaw := range chunks {
		path := "groundingMetadata.groundingChunks[" + itoa(index) + "]"
		chunk, err := decodeObject(chunkRaw)
		if err != nil {
			anomaly(&result.Anomalies, &result.Response.Anomalies, path, "chunk is not an object", cloneRaw(chunkRaw))
			continue
		}
		webRaw, ok := field(chunk, "web")
		if !ok {
			anomaly(&result.Anomalies, &result.Response.Anomalies, path, "unsupported chunk type", cloneRaw(chunkRaw))
			continue
		}
		web, err := decodeObject(webRaw)
		if err != nil {
			anomaly(&result.Anomalies, &result.Response.Anomalies, path+".web", "web is not an object", cloneRaw(webRaw))
			continue
		}
		citation := canonical.Citation{Index: index}
		if uriRaw, ok := field(web, "uri"); ok {
			if citation.URL, err = decodeString(uriRaw); err != nil {
				anomaly(&result.Anomalies, &result.Response.Anomalies, path+".web.uri", "uri is not a string", cloneRaw(uriRaw))
			}
		}
		if titleRaw, ok := field(web, "title"); ok {
			if citation.Title, err = decodeString(titleRaw); err != nil {
				anomaly(&result.Anomalies, &result.Response.Anomalies, path+".web.title", "title is not a string", cloneRaw(titleRaw))
			}
		}
		citations = append(citations, citation)
	}
	return citations
}

func normalizeGeminiError(raw json.RawMessage, result *Result) *canonical.Error {
	obj, err := decodeObject(raw)
	if err != nil {
		anomaly(&result.Anomalies, &result.Response.Anomalies, "error", "error is not an object", cloneRaw(raw))
		return &canonical.Error{Code: "unknown", Message: compactJSON(raw)}
	}
	normalized := &canonical.Error{Code: "unknown"}
	if codeRaw, ok := field(obj, "code"); ok {
		if code, decodeErr := decodeInt(codeRaw); decodeErr == nil {
			normalized.Code = itoa(code)
			normalized.Retryable = code == 429 || code >= 500
		} else if text, textErr := decodeString(codeRaw); textErr == nil {
			normalized.Code = text
		} else {
			anomaly(&result.Anomalies, &result.Response.Anomalies, "error.code", "code is not an int or string", cloneRaw(codeRaw))
		}
	}
	if statusRaw, ok := field(obj, "status"); ok {
		if status, decodeErr := decodeString(statusRaw); decodeErr == nil && !normalized.Retryable {
			normalized.Retryable = geminiRetryable(status)
		}
	}
	if messageRaw, ok := field(obj, "message"); ok {
		if normalized.Message, err = decodeString(messageRaw); err != nil {
			anomaly(&result.Anomalies, &result.Response.Anomalies, "error.message", "message is not a string", cloneRaw(messageRaw))
		}
	}
	return normalized
}

func geminiRetryable(status string) bool {
	switch status {
	case "UNAVAILABLE", "DEADLINE_EXCEEDED", "RESOURCE_EXHAUSTED", "INTERNAL":
		return true
	default:
		return false
	}
}

func mapGeminiFinish(raw json.RawMessage, result *Result) string {
	value, err := decodeString(raw)
	if err != nil {
		anomaly(&result.Anomalies, &result.Response.Anomalies, "finishReason", "finishReason is not a string", cloneRaw(raw))
		return canonical.FinishUnknown
	}
	switch value {
	case "STOP":
		return canonical.FinishStop
	case "MAX_TOKENS":
		return canonical.FinishMaxTokens
	case "SAFETY", "PROHIBITED_CONTENT":
		return canonical.FinishSafety
	default:
		anomaly(&result.Anomalies, &result.Response.Anomalies, "finishReason", "unknown finish reason: "+value, cloneRaw(raw))
		return canonical.FinishUnknown
	}
}
