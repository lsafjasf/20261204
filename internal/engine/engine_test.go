package engine_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"capabilityrouter/internal/capability"
	"capabilityrouter/internal/engine"
	"capabilityrouter/internal/mockvendor"
)

const pixelPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="

func TestRunUsesToolsImagesAndStructuredJSON(t *testing.T) {
	mock := mockvendor.New()
	probed, err := mock.Probe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	registry := capability.NewRegistry()
	registry.ApplyProbe("local-mock", time.Now(), probed)
	request := capability.Request{
		ModelID: "aurora-7b",
		Prompt:  "calculator 18 * (7 + 3) and inspect this image",
		Tools: []capability.Tool{{
			Type:     "function",
			Function: capability.ToolFunction{Name: "calculator"},
		}},
		ResponseFormat: &capability.ResponseFormat{Type: "json_object"},
		Images: []capability.ImageInput{{
			Name: "pixel.png", MediaType: "image/png", DataBase64: pixelPNG,
		}},
		ContextLength: 16384,
	}
	plan, err := capability.Negotiate(registry, request)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Degraded() {
		t.Fatalf("plan unexpectedly degraded: %v", plan.MissingCapabilities)
	}

	result, err := engine.New(mock).Run(context.Background(), plan)
	if err != nil {
		t.Fatal(err)
	}
	if result.ImagesAccepted != 1 {
		t.Fatalf("images accepted = %d", result.ImagesAccepted)
	}
	if len(result.ToolCalls) != 1 || !strings.Contains(result.ToolCalls[0].Result, `"result":180`) {
		t.Fatalf("tool traces = %+v", result.ToolCalls)
	}
	var structured map[string]any
	if err := json.Unmarshal(result.Structured, &structured); err != nil {
		t.Fatalf("structured JSON invalid: %v (%s)", err, result.Structured)
	}
	if structured["model"] != "aurora-7b" {
		t.Fatalf("structured model = %v", structured["model"])
	}
}

func TestRunRejectsInvalidMultimodalPayload(t *testing.T) {
	mock := mockvendor.New()
	probed, err := mock.Probe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	registry := capability.NewRegistry()
	registry.ApplyProbe("local-mock", time.Now(), probed)
	plan, err := capability.Negotiate(registry, capability.Request{
		ModelID: "aurora-7b",
		Prompt:  "inspect image",
		Images: []capability.ImageInput{{
			Name: "bad.png", MediaType: "image/png", DataBase64: "aGVsbG8=",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.New(mock).Run(context.Background(), plan); err == nil {
		t.Fatal("expected invalid image payload to fail")
	}
}
