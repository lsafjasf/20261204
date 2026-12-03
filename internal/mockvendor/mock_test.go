package mockvendor

import (
	"context"
	"errors"
	"strings"
	"testing"

	"capabilityrouter/internal/capability"
	"capabilityrouter/internal/provider"
)

func TestProbeReflectsLocalDrift(t *testing.T) {
	mock := New()
	stable, err := mock.Probe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !capabilitiesFor(stable, "aurora-7b").Multimodal {
		t.Fatal("stable aurora should support multimodal")
	}
	mock.SetDrift(true)
	drifted, err := mock.Probe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if capabilitiesFor(drifted, "aurora-7b").Multimodal {
		t.Fatal("drifted aurora should not support multimodal")
	}
	if !capabilitiesFor(drifted, "sprint-3b").ToolCalling {
		t.Fatal("drifted sprint should advertise tool calling")
	}
}

func TestMockRejectsIncompatibleParameters(t *testing.T) {
	mock := New()
	_, err := mock.Complete(context.Background(), provider.CompletionRequest{
		ModelID: "sprint-3b",
		Prompt:  "use a tool",
		Tools: []capability.Tool{{
			Type:     "function",
			Function: capability.ToolFunction{Name: "word_count"},
		}},
	})
	if !errors.Is(err, provider.ErrIncompatibleParameter) {
		t.Fatalf("expected incompatible parameter error, got %v", err)
	}
}

func TestMockStreamsWithoutNetwork(t *testing.T) {
	mock := New()
	events, errs := mock.Stream(context.Background(), provider.CompletionRequest{
		ModelID:         "aurora-7b",
		Prompt:          "stream a local response",
		ContextLength:   32768,
		MaxOutputTokens: 128,
	})
	var text strings.Builder
	done := false
	for events != nil || errs != nil {
		select {
		case event, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			text.WriteString(event.Text)
			done = done || event.Done
		case err, ok := <-errs:
			if !ok {
				errs = nil
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if !done {
		t.Fatal("stream did not emit done event")
	}
	if !strings.Contains(text.String(), "本地 mock") {
		t.Fatalf("stream text = %q", text.String())
	}
}

func TestToolCallingFlow(t *testing.T) {
	mock := New()
	request := provider.CompletionRequest{
		ModelID: "aurora-7b",
		Prompt:  "calculate 8 * (3 + 2)",
		Tools: []capability.Tool{{
			Type:     "function",
			Function: capability.ToolFunction{Name: "calculator"},
		}},
		ContextLength: 32768,
	}
	first, err := mock.Complete(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if first.FinishReason != "tool_calls" || len(first.ToolCalls) != 1 {
		t.Fatalf("expected one mock tool call, got %+v", first)
	}
	request.ToolResults = []provider.ToolResult{{
		CallID: first.ToolCalls[0].ID, Name: "calculator", Content: `{"result":40}`,
	}}
	second, err := mock.Complete(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.ToolCalls) != 0 || !strings.Contains(second.Text, "calculator") {
		t.Fatalf("unexpected final response: %+v", second)
	}
}

func capabilitiesFor(models []capability.ProbeModel, id string) capability.Capabilities {
	for _, model := range models {
		if model.ModelID == id {
			return model.Capabilities
		}
	}
	return capability.Capabilities{}
}
