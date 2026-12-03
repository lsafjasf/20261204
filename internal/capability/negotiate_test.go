package capability_test

import (
	"strings"
	"testing"
	"time"

	"capabilityrouter/internal/capability"
)

func testRegistry() *capability.Registry {
	registry := capability.NewRegistry()
	registry.ApplyProbe("local-mock", time.Now(), []capability.ProbeModel{
		{
			Provider: "local-mock",
			ModelID:  "full",
			Name:     "Full model",
			Capabilities: capability.Capabilities{
				ToolCalling: true, Streaming: true, StructuredJSON: true,
				Multimodal: true, ContextLength: 32768,
			},
		},
		{
			Provider: "local-mock",
			ModelID:  "weak",
			Name:     "Weak model",
			Capabilities: capability.Capabilities{
				StructuredJSON: true, ContextLength: 2048,
			},
		},
	})
	return registry
}

func fullRequest() capability.Request {
	return capability.Request{
		Prompt: "calculate and describe the image",
		Tools: []capability.Tool{{
			Type:     "function",
			Function: capability.ToolFunction{Name: "calculator"},
		}},
		Stream:         true,
		ResponseFormat: &capability.ResponseFormat{Type: "json_object"},
		Images: []capability.ImageInput{{
			Name: "pixel.png", MediaType: "image/png", DataBase64: "aGVsbG8=", Width: 1, Height: 1,
		}},
		ContextLength: 16384,
	}
}

func TestNegotiateAutoRoutesToCommonCapabilities(t *testing.T) {
	plan, err := capability.Negotiate(testRegistry(), fullRequest())
	if err != nil {
		t.Fatal(err)
	}
	if plan.Model.ID != "full" {
		t.Fatalf("selected %q, want full", plan.Model.ID)
	}
	if plan.Degraded() {
		t.Fatalf("expected compatible plan, missing=%v", plan.MissingCapabilities)
	}
	if !plan.Payload.Stream || len(plan.Payload.Tools) != 1 || plan.Payload.ResponseFormat == nil {
		t.Fatalf("negotiated payload lost supported parameters: %+v", plan.Payload)
	}
	if len(plan.Payload.Images) != 1 || plan.Payload.Images[0].DataBase64 == "" {
		t.Fatalf("supported image payload was stripped")
	}
	if plan.NegotiatedContext != 16384 {
		t.Fatalf("context = %d, want negotiated request context 16384", plan.NegotiatedContext)
	}
}

func TestNegotiateStripsIncompatibleParametersAndBuildsChain(t *testing.T) {
	request := fullRequest()
	request.ModelID = "weak"
	plan, err := capability.Negotiate(testRegistry(), request)
	if err != nil {
		t.Fatal(err)
	}
	wantMissing := []capability.Capability{
		capability.ToolCalling,
		capability.Streaming,
		capability.Multimodal,
		capability.ContextLength,
	}
	if len(plan.MissingCapabilities) != len(wantMissing) {
		t.Fatalf("missing = %v, want %v", plan.MissingCapabilities, wantMissing)
	}
	for index, expected := range wantMissing {
		if plan.MissingCapabilities[index] != expected {
			t.Fatalf("missing[%d] = %s, want %s", index, plan.MissingCapabilities[index], expected)
		}
	}
	if len(plan.DegradationChain) != len(wantMissing) {
		t.Fatalf("chain length = %d", len(plan.DegradationChain))
	}
	if plan.Payload.Tools != nil || plan.Payload.Stream || plan.Payload.Images != nil {
		t.Fatalf("incompatible parameters escaped sanitization: %+v", plan.Payload)
	}
	if plan.Payload.ResponseFormat == nil {
		t.Fatalf("supported structured JSON was removed")
	}
	if !strings.Contains(plan.Payload.Prompt, "[图片载荷已移除") {
		t.Fatalf("image metadata fallback missing from prompt: %q", plan.Payload.Prompt)
	}
	if plan.DegradationChain[0].RemovedParameter != "tools" {
		t.Fatalf("first chain step = %+v", plan.DegradationChain[0])
	}
}

func TestNegotiateTruncatesWhenPromptExceedsContext(t *testing.T) {
	registry := testRegistry()
	request := capability.Request{
		ModelID: "weak",
		Prompt:  strings.Repeat("很长很长的上下文内容。", 2000),
	}
	plan, err := capability.Negotiate(registry, request)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.Payload.Truncated {
		t.Fatalf("expected prompt truncation, tokens=%d", plan.Payload.PromptTokens)
	}
	if !contains(plan.MissingCapabilities, capability.ContextLength) {
		t.Fatalf("context capability not marked missing: %v", plan.MissingCapabilities)
	}
	if plan.Payload.PromptTokens > plan.NegotiatedContext {
		t.Fatalf("prompt tokens %d exceed context %d", plan.Payload.PromptTokens, plan.NegotiatedContext)
	}
}

func contains(items []capability.Capability, wanted capability.Capability) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}
