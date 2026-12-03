package normalize

import (
	"encoding/json"
	"testing"

	"normgate/internal/canonical"
)

func TestOpenAIHappyPath(t *testing.T) {
	raw := json.RawMessage(`{
		"id": "c-1",
		"model": "gpt-x",
		"choices": [{
			"index": 0,
			"finish_reason": "tool_calls",
			"message": {
				"role": "assistant",
				"content": "ok",
				"tool_calls": [{"id": "call-1", "function": {"name": "fn", "arguments": "{\"k\":1}"}}],
				"annotations": [{"type": "url_citation", "url_citation": {"title": "doc", "url": "https://example.com"}}]
			}
		}]
	}`)
	adapter, err := Get(canonical.ProviderOpenAI)
	if err != nil {
		t.Fatalf("get adapter: %v", err)
	}
	result, err := adapter.Normalize(raw)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if result.Response.HasAnomalies() {
		t.Fatalf("unexpected anomalies: %v", result.Response.Anomalies)
	}
	if result.Response.FinishReason != canonical.FinishToolCalls {
		t.Fatalf("finish reason = %q", result.Response.FinishReason)
	}
	call := result.Response.Messages[0].ToolCalls[0]
	if call.Name != "fn" || string(call.Arguments) != `{"k":1}` {
		t.Fatalf("tool call normalized incorrectly: %+v", call)
	}
	citation := result.Response.Messages[0].Citations[0]
	if citation.Title != "doc" || citation.URL != "https://example.com" {
		t.Fatalf("citation normalized incorrectly: %+v", citation)
	}
}

func TestOpenAIBadArgumentsAreAnomaliesAndKeepOldValue(t *testing.T) {
	raw := json.RawMessage(`{
		"id": "c-2",
		"model": "gpt-x",
		"choices": [{
			"finish_reason": "tool_calls",
			"message": {
				"role": "assistant",
				"tool_calls": [
					{
						"id": "call-2",
						"function": {"name": "fn", "arguments": "{bad"}
					}
				]
			}
		}]
	}`)
	adapter, _ := Get(canonical.ProviderOpenAI)
	result, err := adapter.Normalize(raw)
	if err != nil {
		t.Fatalf("malformed arguments must be an anomaly, not a fatal error: %v", err)
	}
	if !result.Response.HasAnomalies() {
		t.Fatal("expected anomaly for invalid arguments")
	}
	if result.Anomalies[0].OldValue == nil {
		t.Fatalf("old value must be retained, got %s", result.Anomalies[0].OldValue)
	}
	var oldText string
	if err := json.Unmarshal(result.Anomalies[0].OldValue, &oldText); err != nil || oldText != "{bad" {
		t.Fatalf("old value must retain the original provider string, got %v", err)
	}
	if string(result.Response.Messages[0].ToolCalls[0].Arguments) != "null" {
		t.Fatal("invalid arguments must be neutralized to null")
	}
}

func TestOpenAIMissingChoicesIsFatal(t *testing.T) {
	adapter, _ := Get(canonical.ProviderOpenAI)
	if _, err := adapter.Normalize(json.RawMessage(`{"id":"c","model":"gpt-x"}`)); err == nil {
		t.Fatal("missing choices must fail normalization")
	}
}

func TestAnthropicToolUseAndError(t *testing.T) {
	adapter, _ := Get(canonical.ProviderAnthropic)
	raw := json.RawMessage(`{
		"id": "m-1",
		"model": "claude-x",
		"stop_reason": "tool_use",
		"content": [
			{"type": "text", "text": "working"},
			{"type": "tool_use", "id": "tu-1", "name": "fn", "input": {"k": "v"}}
		]
	}`)
	result, err := adapter.Normalize(raw)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if result.Response.FinishReason != canonical.FinishToolCalls {
		t.Fatalf("finish reason = %q", result.Response.FinishReason)
	}
	if got := result.Response.Messages[0].ToolCalls[0]; got.Name != "fn" || string(got.Arguments) != `{"k":"v"}` {
		t.Fatalf("tool call = %+v", got)
	}

	errorResult, err := adapter.Normalize(json.RawMessage(`{"type":"error","error":{"type":"overloaded_error","message":"Overloaded."}}`))
	if err != nil {
		t.Fatalf("error envelope should normalize, got %v", err)
	}
	if errorResult.Response.Error == nil || !errorResult.Response.Error.Retryable {
		t.Fatalf("error normalization wrong: %+v", errorResult.Response.Error)
	}
}

func TestGeminiFunctionCallAndGrounding(t *testing.T) {
	adapter, _ := Get(canonical.ProviderGemini)
	raw := json.RawMessage(`{
		"responseId": "r-1",
		"modelVersion": "gemini-x",
		"candidates": [{
			"finishReason": "STOP",
			"content": {"role": "model", "parts": [
				{"text": "hello"},
				{"functionCall": {"id": "fc-1", "name": "fn", "args": {"k": 1}}}
			]}
		}],
		"groundingMetadata": {"groundingChunks": [{"web": {"uri": "https://example.com", "title": "src"}}]}
	}`)
	result, err := adapter.Normalize(raw)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if result.Response.HasAnomalies() {
		t.Fatalf("unexpected anomalies: %v", result.Response.Anomalies)
	}
	call := result.Response.Messages[0].ToolCalls[0]
	if call.ID != "fc-1" || string(call.Arguments) != `{"k":1}` {
		t.Fatalf("function call = %+v", call)
	}
	if result.Response.Messages[0].Citations[0].URL != "https://example.com" {
		t.Fatalf("grounding citation lost: %+v", result.Response.Messages[0].Citations)
	}
}

func TestUnknownProvider(t *testing.T) {
	if _, err := Get("acme"); err == nil {
		t.Fatal("unknown provider must error")
	}
}
