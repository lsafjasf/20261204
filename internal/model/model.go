// Package model defines the request/response domain shapes shared by the
// planner, mock registry, report renderer and CLI application layer.
package model

// ModelConfig describes the target model window and the token budget split.
type ModelConfig struct {
	ID                  string `json:"id"`
	ContextWindow       int    `json:"context_window"`
	ReserveOutputTokens int    `json:"reserve_output_tokens"`
	SafetyMarginTokens  int    `json:"safety_margin_tokens"`
	RequestOverheadTok  int    `json:"request_overhead_tokens"`
}

// InputAllowance is the token budget available for the compressed input:
// the context window minus the reserved output tokens and the safety margin.
func (m ModelConfig) InputAllowance() int {
	return m.ContextWindow - m.ReserveOutputTokens - m.SafetyMarginTokens
}

// LockedItem is a single entry of the locked layer. Hard constraints carry
// Hard=true and must be retained verbatim; they are registered with the local
// mock response file instead of being compressed.
type LockedItem struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	Hard           bool   `json:"hard"`
	Compressible   bool   `json:"compressible,omitempty"`
	Source         string `json:"source,omitempty"`
	MockResponseID string `json:"mock_response_id,omitempty"`
	Text           string `json:"text"`
}

// GoalNote is a supplementary note attached to the current goal.
type GoalNote struct {
	ID           string `json:"id"`
	Compressible bool   `json:"compressible,omitempty"`
	Text         string `json:"text"`
}

// Goal is the current task statement plus optional supplementary notes.
type Goal struct {
	Statement string     `json:"statement"`
	Notes     []GoalNote `json:"notes"`
}

// HistoryTurn is one prior dialogue turn in the history-summary layer.
type HistoryTurn struct {
	Index int    `json:"index"`
	Role  string `json:"role"`
	Text  string `json:"text"`
}

// Request is the input JSON document consumed by the budget gate.
type Request struct {
	RequestID string        `json:"request_id"`
	Title     string        `json:"title"`
	Model     ModelConfig   `json:"model"`
	Locked    []LockedItem  `json:"locked"`
	Goal      Goal          `json:"goal"`
	History   []HistoryTurn `json:"history"`
}
