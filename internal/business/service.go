package business

import (
	"errors"
	"fmt"

	"normgate/internal/canonical"
)

// ErrBlocked is returned when a payload failed normalization or carries
// anomalies; such payloads are forbidden from entering the business layer.
var ErrBlocked = errors.New("business: payload blocked by normalization gate")

// Decision is the business-layer result for a clean canonical response.
type Decision struct {
	Accepted      bool     `json:"accepted"`
	Provider      string   `json:"provider"`
	Model         string   `json:"model"`
	FinishReason  string   `json:"finish_reason"`
	ToolCallCount int      `json:"tool_call_count"`
	CitationCount int      `json:"citation_count"`
	ErrorMessage  string   `json:"error_message,omitempty"`
	Reasons       []string `json:"reasons,omitempty"`
}

// Service is the only entry point into business logic. It never receives raw
// provider payloads and rejects anything the normalization gate flags.
type Service struct{}

// NewService constructs the business service.
func NewService() *Service { return &Service{} }

// Handle processes a fully normalized, anomaly-free response.
func (Service) Handle(resp *canonical.Response) (*Decision, error) {
	if resp == nil {
		return nil, fmt.Errorf("%w: nil response", ErrBlocked)
	}
	if resp.HasAnomalies() {
		return nil, fmt.Errorf("%w: %d field anomaly(ies)", ErrBlocked, len(resp.Anomalies))
	}

	decision := &Decision{
		Accepted:     true,
		Provider:     resp.Provider,
		Model:        resp.Model,
		FinishReason: resp.FinishReason,
	}
	for _, message := range resp.Messages {
		decision.ToolCallCount += len(message.ToolCalls)
		decision.CitationCount += len(message.Citations)
	}
	if resp.Error != nil {
		decision.Accepted = false
		decision.ErrorMessage = resp.Error.Message
		decision.Reasons = append(decision.Reasons, "provider_error:"+resp.Error.Code)
	}
	if resp.FinishReason == canonical.FinishMaxTokens {
		decision.Reasons = append(decision.Reasons, "truncated")
	}
	if resp.FinishReason == canonical.FinishSafety {
		decision.Accepted = false
		decision.Reasons = append(decision.Reasons, "safety_block")
	}
	return decision, nil
}
