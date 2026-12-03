package contract

import (
	"encoding/json"
	"fmt"
)

// PriorityV1 is the v1 natural-language priority enum.
type PriorityV1 string

// UnmarshalJSON enforces the v1 enum through encoding/json itself.
func (p *PriorityV1) UnmarshalJSON(data []byte) error {
	var v string
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	switch v {
	case "low", "medium", "high", "urgent":
		*p = PriorityV1(v)
		return nil
	default:
		return fmt.Errorf("v1 priority %q not in [low medium high urgent]", v)
	}
}

// SentimentV1 is the v1 sentiment enum.
type SentimentV1 string

func (s *SentimentV1) UnmarshalJSON(data []byte) error {
	var v string
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	switch v {
	case "positive", "neutral", "negative":
		*s = SentimentV1(v)
		return nil
	default:
		return fmt.Errorf("v1 sentiment %q not in [positive neutral negative]", v)
	}
}

// MetadataV1 is the nested v1 metadata object.
type MetadataV1 struct {
	Language string `json:"language"`
	Channel  string `json:"channel"`
}

// TriageV1 is the typed old contract used by legacy prompts/callers/parsers.
type TriageV1 struct {
	TicketID       string      `json:"ticket_id"`
	Category       string      `json:"category"`
	Priority       PriorityV1  `json:"priority"`
	Summary        string      `json:"summary"`
	Sentiment      SentimentV1 `json:"sentiment,omitempty"`
	Confidence     float64     `json:"confidence,omitempty"`
	Tags           []string    `json:"tags,omitempty"`
	Assignee       string      `json:"assignee,omitempty"`
	EstimatedHours float64     `json:"estimated_hours,omitempty"`
	Metadata       MetadataV1  `json:"metadata,omitempty"`
	CreatedAt      string      `json:"created_at,omitempty"`
}

// SeverityV2 is the v2 P0-P3 (+blocker) severity code enum.
type SeverityV2 string

func (s *SeverityV2) UnmarshalJSON(data []byte) error {
	var v string
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	switch v {
	case "P0", "P1", "P2", "P3", "blocker":
		*s = SeverityV2(v)
		return nil
	default:
		return fmt.Errorf("v2 severity %q not in [P0 P1 P2 P3 blocker]", v)
	}
}

// SentimentV2 is the renamed v2 sentiment enum.
type SentimentV2 string

func (s *SentimentV2) UnmarshalJSON(data []byte) error {
	var v string
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	switch v {
	case "satisfied", "neutral", "frustrated":
		*s = SentimentV2(v)
		return nil
	default:
		return fmt.Errorf("v2 sentiment %q not in [satisfied neutral frustrated]", v)
	}
}

// OwnerV2 is the object-form assignee in v2.
type OwnerV2 struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
}

// EstimateV2 is the structured duration in v2.
type EstimateV2 struct {
	Value float64 `json:"value"`
	Unit  string  `json:"unit"`
}

// TriageV2 is the typed new contract target.
type TriageV2 struct {
	CaseID          string      `json:"case_id"`
	IssueCategory   string      `json:"issue_category"`
	Severity        SeverityV2  `json:"severity"`
	Summary         string      `json:"summary"`
	Locale          string      `json:"locale"`
	Owner           OwnerV2     `json:"owner"`
	Channel         string      `json:"channel,omitempty"`
	Sentiment       SentimentV2 `json:"sentiment,omitempty"`
	ConfidenceScore float64     `json:"confidence_score,omitempty"`
	Labels          []string    `json:"labels,omitempty"`
	Estimate        *EstimateV2 `json:"estimate,omitempty"`
	CreatedAt       string      `json:"created_at,omitempty"`
}
