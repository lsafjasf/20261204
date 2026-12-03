package business

import (
	"errors"
	"testing"

	"normgate/internal/canonical"
)

func TestCleanResponseAccepted(t *testing.T) {
	service := NewService()
	resp := &canonical.Response{
		Provider:     canonical.ProviderOpenAI,
		Model:        "gpt-x",
		FinishReason: canonical.FinishToolCalls,
		Messages: []canonical.Message{{
			ToolCalls: []canonical.ToolCall{{Name: "fn"}},
			Citations: []canonical.Citation{{Title: "doc"}},
		}},
	}
	decision, err := service.Handle(resp)
	if err != nil {
		t.Fatalf("clean response must reach business layer: %v", err)
	}
	if !decision.Accepted || decision.ToolCallCount != 1 || decision.CitationCount != 1 {
		t.Fatalf("decision wrong: %+v", decision)
	}
}

func TestAnomalousResponseRejected(t *testing.T) {
	service := NewService()
	resp := &canonical.Response{Anomalies: []string{"tool_calls: bad arguments"}}

	_, err := service.Handle(resp)
	if !errors.Is(err, ErrBlocked) {
		t.Fatalf("expected ErrBlocked, got %v", err)
	}
}

func TestNilResponseRejected(t *testing.T) {
	if _, err := NewService().Handle(nil); !errors.Is(err, ErrBlocked) {
		t.Fatalf("nil response must be blocked, got %v", err)
	}
}

func TestProviderErrorMarksDecisionNotAccepted(t *testing.T) {
	decision, err := NewService().Handle(&canonical.Response{
		FinishReason: canonical.FinishError,
		Error:        &canonical.Error{Code: "rate_limit_exceeded", Message: "slow down"},
	})
	if err != nil {
		t.Fatalf("clean error envelope should be handled, got %v", err)
	}
	if decision.Accepted || decision.ErrorMessage != "slow down" {
		t.Fatalf("decision wrong: %+v", decision)
	}
}
