// Package mockresp loads the repository-local mock response registry used for
// non-deletable constraints and for the post-budget mock generation. The
// gate never calls an external model API: every receipt is served from the
// local JSON file (or a deterministic built-in default).
package mockresp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ConstraintResponse is the mock receipt for one locked (hard) constraint.
type ConstraintResponse struct {
	ID       string `json:"id"`
	Scope    string `json:"scope"`
	TargetID string `json:"target_id"`
	Decision string `json:"decision"`
	Source   string `json:"source"`
	Message  string `json:"message"`
}

// CompletionResponse is the mock generation returned after the budget gate
// passes.
type CompletionResponse struct {
	ID                string `json:"id"`
	Via               string `json:"via"`
	CompletionTokens  int    `json:"completion_tokens"`
	CompletionPreview string `json:"completion_preview"`
}

// File is the decoded mock registry. Both sections are maps keyed by the mock
// response identifier.
type File struct {
	ConstraintResponses map[string]ConstraintResponse `json:"constraint_responses"`
	CompletionResponses map[string]CompletionResponse `json:"completion_responses"`
	path                string
}

// Load reads and decodes the mock registry at path.
func Load(path string) (*File, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve mock path: %w", err)
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("read mock file %s: %w", abs, err)
	}
	var file File
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("decode mock file: %w", err)
	}
	file.path = abs
	if file.ConstraintResponses == nil {
		file.ConstraintResponses = map[string]ConstraintResponse{}
	}
	if file.CompletionResponses == nil {
		file.CompletionResponses = map[string]CompletionResponse{}
	}
	return &file, nil
}

// Path returns the absolute path of the loaded mock file.
func (f *File) Path() string { return f.path }

// RetainConstraint returns the mock receipt for a hard constraint. When the
// registry has no explicit entry the deterministic retain_verbatim receipt is
// returned so that the gate never rewrites a hard constraint.
func (f *File) RetainConstraint(mockResponseID, targetID string) ConstraintResponse {
	if receipt, ok := f.ConstraintResponses[mockResponseID]; ok {
		if receipt.Decision == "" {
			receipt.Decision = "retain_verbatim"
		}
		if receipt.Source == "" {
			receipt.Source = "local-mock"
		}
		if receipt.TargetID == "" {
			receipt.TargetID = targetID
		}
		if receipt.ID == "" {
			receipt.ID = mockResponseID
		}
		return receipt
	}
	return ConstraintResponse{
		ID:       mockResponseID,
		Scope:    "locked_constraint",
		TargetID: targetID,
		Decision: "retain_verbatim",
		Source:   "local-mock",
		Message:  "本地 mock 回执：不可删除硬约束逐字保留，不参与压缩改写。",
	}
}

// CompletionID derives the deterministic mock completion identifier for a
// request id, e.g. "ctx-fit-002" -> "MOCK-COMP-FIT-002".
func CompletionID(requestID string) string {
	suffix := requestID
	if idx := strings.Index(suffix, "-"); idx >= 0 {
		suffix = suffix[idx+1:]
	}
	return "MOCK-COMP-" + strings.ToUpper(suffix)
}

// Complete returns the registered mock completion for the request. It looks
// up the derived completion id and falls back to a deterministic placeholder
// when the registry does not declare one.
func (f *File) Complete(requestID string) CompletionResponse {
	id := CompletionID(requestID)
	if response, ok := f.CompletionResponses[id]; ok {
		if response.ID == "" {
			response.ID = id
		}
		if response.Via == "" {
			response.Via = "local-mock"
		}
		return response
	}
	return CompletionResponse{
		ID:                id,
		Via:               "local-mock",
		CompletionTokens:  46,
		CompletionPreview: "【本地 mock 生成】预算校验通过，分级压缩完成，可以继续生成。",
	}
}
