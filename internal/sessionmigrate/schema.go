package sessionmigrate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
)

// V1Document is the legacy session-state/1.0 layout read by old clients.
type V1Document struct {
	SchemaVersion string       `json:"schema_version"`
	SessionID     string       `json:"session_id"`
	Title         string       `json:"title"`
	CreatedAt     string       `json:"created_at"`
	UpdatedAt     string       `json:"updated_at"`
	Branches      []V1Branch   `json:"branches"`
	Messages      []V1Message  `json:"messages"`
	Summaries     []V1Summary  `json:"summaries"`
	ToolPlans     []V1ToolPlan `json:"tool_plans"`
}

// V1Branch models the implicit relation fields of schema 1.0.
type V1Branch struct {
	ID             string `json:"id"`
	Title          string `json:"title,omitempty"`
	ParentID       string `json:"parent_id,omitempty"`
	ForkMessageID  string `json:"fork_message_id,omitempty"`
	MergedInto     string `json:"merged_into,omitempty"`
	MergeMessageID string `json:"merge_message_id,omitempty"`
	CreatedAt      string `json:"created_at,omitempty"`
}

// V1Message stores branch ownership as a scalar branch id plus per-branch seq.
type V1Message struct {
	ID        string `json:"id"`
	Role      string `json:"role"`
	Content   string `json:"content"`
	CreatedAt string `json:"created_at,omitempty"`
	BranchID  string `json:"branch_id"`
	Seq       int    `json:"seq"`
}

// V1Summary is scoped to a branch through a plain branch id.
type V1Summary struct {
	ID          string `json:"id"`
	Text        string `json:"text"`
	CreatedAt   string `json:"created_at,omitempty"`
	BranchID    string `json:"branch_id"`
	UptoMessage string `json:"upto_message,omitempty"`
}

// V1ToolStep is one step of a legacy tool plan.
type V1ToolStep struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	State string `json:"state,omitempty"`
}

// V1ToolPlan uses the legacy field names state/arguments.
type V1ToolPlan struct {
	ID        string          `json:"id"`
	Title     string          `json:"title"`
	CreatedAt string          `json:"created_at,omitempty"`
	BranchID  string          `json:"branch_id,omitempty"`
	State     string          `json:"state"`
	Arguments json.RawMessage `json:"arguments"`
	Steps     []V1ToolStep    `json:"steps"`
}

// V2SessionMeta wraps session metadata in schema 2.0.
type V2SessionMeta struct {
	SessionID  string `json:"session_id"`
	Title      string `json:"title"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
	MigratedAt string `json:"migrated_at,omitempty"`
}

// V2Position locates a message inside a branch with a zero-based index.
type V2Position struct {
	BranchID string `json:"branch_id"`
	Index    int    `json:"index"`
}

// V2Message is the schema 2.0 message shape.
type V2Message struct {
	ID        string     `json:"id"`
	Role      string     `json:"role"`
	Content   string     `json:"content"`
	CreatedAt string     `json:"created_at,omitempty"`
	Position  V2Position `json:"position"`
}

// V2Scope scopes summaries and tool plans to a branch or the whole session.
type V2Scope struct {
	Kind     string `json:"kind"`
	BranchID string `json:"branch_id,omitempty"`
}

// V2Summary is the schema 2.0 summary shape.
type V2Summary struct {
	ID          string  `json:"id"`
	Text        string  `json:"text"`
	CreatedAt   string  `json:"created_at,omitempty"`
	Scope       V2Scope `json:"scope"`
	UptoMessage string  `json:"upto_message,omitempty"`
}

// V2BranchRelation describes an explicit parent/fork relation.
type V2BranchRelation struct {
	BranchID      string `json:"branch_id"`
	ForkAtMessage string `json:"fork_at_message,omitempty"`
}

// V2MergeRelation describes an explicit merge edge.
type V2MergeRelation struct {
	Into      string `json:"into"`
	AtMessage string `json:"at_message,omitempty"`
}

// V2Branch carries explicit parent and merge relations in schema 2.0.
type V2Branch struct {
	ID        string            `json:"id"`
	Title     string            `json:"title,omitempty"`
	CreatedAt string            `json:"created_at,omitempty"`
	Parent    *V2BranchRelation `json:"parent"`
	Merge     *V2MergeRelation  `json:"merge"`
}

// V2ToolStep normalizes step state to the v2 vocabulary.
type V2ToolStep struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status,omitempty"`
}

// V2Resume is the resumable checkpoint attached to pending tool plans.
type V2Resume struct {
	FromStep   int    `json:"from_step"`
	Checkpoint string `json:"checkpoint"`
	UpdatedAt  string `json:"updated_at"`
}

// V2ToolPlan is the normalized, resumable schema 2.0 tool plan.
type V2ToolPlan struct {
	ID        string          `json:"id"`
	Title     string          `json:"title"`
	CreatedAt string          `json:"created_at,omitempty"`
	Scope     V2Scope         `json:"scope"`
	Status    string          `json:"status"`
	Input     json.RawMessage `json:"input"`
	Steps     []V2ToolStep    `json:"steps"`
	Resume    *V2Resume       `json:"resume"`
}

// LegacyExtension preserves an unknown source field that the judge allowed
// to survive into schema 2.0 without touching the strict v1 projection.
type LegacyExtension struct {
	Path  string          `json:"path"`
	Kind  string          `json:"kind"`
	Value json.RawMessage `json:"value"`
}

// V2Document is the upgraded session state.
type V2Document struct {
	SchemaVersion    string            `json:"schema_version"`
	Session          V2SessionMeta     `json:"session"`
	Branches         []V2Branch        `json:"branches"`
	Messages         []V2Message       `json:"messages"`
	Summaries        []V2Summary       `json:"summaries"`
	ToolPlans        []V2ToolPlan      `json:"tool_plans"`
	LegacyExtensions []LegacyExtension `json:"legacy_extensions,omitempty"`
}

var allowedV1Roles = map[string]bool{
	"user": true, "assistant": true, "system": true, "tool": true,
}

var allowedTopLevelKeys = map[string]bool{
	"schema_version": true, "session_id": true, "title": true,
	"created_at": true, "updated_at": true, "branches": true,
	"messages": true, "summaries": true, "tool_plans": true,
}

var allowedBranchKeys = map[string]bool{
	"id": true, "title": true, "parent_id": true, "fork_message_id": true,
	"merged_into": true, "merge_message_id": true, "created_at": true,
}

var allowedMessageKeys = map[string]bool{
	"id": true, "role": true, "content": true, "created_at": true,
	"branch_id": true, "seq": true,
}

var allowedSummaryKeys = map[string]bool{
	"id": true, "text": true, "created_at": true, "branch_id": true,
	"upto_message": true,
}

var allowedToolPlanKeys = map[string]bool{
	"id": true, "title": true, "created_at": true, "branch_id": true, "state": true,
	"arguments": true, "steps": true,
}

var allowedToolStepKeys = map[string]bool{
	"id": true, "title": true, "state": true,
}

// scanInput inspects raw legacy JSON for fields and enum values that the
// registered session-state/1.0 contract does not know. Findings are sorted
// by path so reports are deterministic across runs.
func scanInput(raw []byte) ([]Finding, error) {
	var root map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&root); err != nil {
		return nil, fmt.Errorf("decode legacy session: %w", err)
	}
	var findings []Finding
	addUnknown := func(path, field string) {
		findings = append(findings, Finding{
			Source: SourceInput, Path: path, Field: field, Kind: KindUnknownField,
			Client: "legacy-client", ClientVersion: SchemaV1,
		})
	}
	for key := range root {
		if !allowedTopLevelKeys[key] {
			addUnknown(key, key)
		}
	}
	scanObjectArray(root, "branches", func(i int, obj map[string]any) {
		for key := range obj {
			if !allowedBranchKeys[key] {
				addUnknown(fmt.Sprintf("branches[%d].%s", i, key), key)
			}
		}
	})
	scanObjectArray(root, "messages", func(i int, obj map[string]any) {
		for key := range obj {
			if !allowedMessageKeys[key] {
				addUnknown(fmt.Sprintf("messages[%d].%s", i, key), key)
			}
		}
		if role, ok := obj["role"].(string); ok && !allowedV1Roles[role] {
			findings = append(findings, Finding{
				Source: SourceInput, Path: fmt.Sprintf("messages[%d].role", i),
				Field: "role", Kind: KindUnknownEnum, Actual: role,
				Client: "legacy-client", ClientVersion: SchemaV1,
			})
		}
	})
	scanObjectArray(root, "summaries", func(i int, obj map[string]any) {
		for key := range obj {
			if !allowedSummaryKeys[key] {
				addUnknown(fmt.Sprintf("summaries[%d].%s", i, key), key)
			}
		}
	})
	scanObjectArray(root, "tool_plans", func(i int, obj map[string]any) {
		for key := range obj {
			if !allowedToolPlanKeys[key] {
				addUnknown(fmt.Sprintf("tool_plans[%d].%s", i, key), key)
			}
		}
	})
	sort.SliceStable(findings, func(i, j int) bool { return findings[i].Path < findings[j].Path })
	return findings, nil
}

func scanObjectArray(root map[string]any, key string, visit func(int, map[string]any)) {
	items, ok := root[key].([]any)
	if !ok {
		return
	}
	for i, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		visit(i, obj)
	}
}

// decodeStrictV1 decodes data as a strict session-state/1.0 document; any
// unknown field makes the decode fail, proving old clients cannot read
// structures outside the v1 contract.
func decodeStrictV1(data []byte) (*V1Document, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var doc V1Document
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	return &doc, nil
}

// marshalIndentJSON renders JSON with two-space indentation and a trailing
// newline, matching the on-disk report/snapshot style.
func marshalIndentJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
