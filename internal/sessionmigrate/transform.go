package sessionmigrate

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

var v1ToV2Status = map[string]string{
	"": "planned", "pending": "planned", "queued": "planned", "todo": "planned",
	"active": "running", "running": "running", "in_progress": "running",
	"waiting": "waiting", "waiting_approval": "waiting", "blocked": "waiting",
	"done": "done", "completed": "done", "complete": "done", "succeeded": "done",
	"error": "failed", "failed": "failed",
	"canceled": "cancelled", "cancelled": "cancelled",
}

func normalizeV2Status(state string) string {
	if v, ok := v1ToV2Status[strings.ToLower(strings.TrimSpace(state))]; ok {
		return v
	}
	return "planned"
}

func projectV1Status(status string) string {
	switch status {
	case "planned":
		return "pending"
	case "running":
		return "active"
	case "waiting":
		return "waiting"
	case "done":
		return "done"
	case "failed":
		return "error"
	case "cancelled":
		return "canceled"
	default:
		return status
	}
}

func migrateBranches(in []V1Branch) []V2Branch {
	out := make([]V2Branch, 0, len(in))
	for _, b := range in {
		v2 := V2Branch{ID: b.ID, Title: b.Title, CreatedAt: b.CreatedAt}
		if b.ParentID != "" {
			v2.Parent = &V2BranchRelation{BranchID: b.ParentID, ForkAtMessage: b.ForkMessageID}
		}
		if b.MergedInto != "" {
			v2.Merge = &V2MergeRelation{Into: b.MergedInto, AtMessage: b.MergeMessageID}
		}
		out = append(out, v2)
	}
	return out
}

func migrateMessages(in []V1Message) []V2Message {
	out := make([]V2Message, 0, len(in))
	for _, m := range in {
		index := m.Seq - 1
		if index < 0 {
			index = 0
		}
		out = append(out, V2Message{
			ID:        m.ID,
			Role:      m.Role,
			Content:   m.Content,
			CreatedAt: m.CreatedAt,
			Position:  V2Position{BranchID: m.BranchID, Index: index},
		})
	}
	return out
}

func migrateSummaries(in []V1Summary) []V2Summary {
	out := make([]V2Summary, 0, len(in))
	for _, s := range in {
		out = append(out, V2Summary{
			ID:          s.ID,
			Text:        s.Text,
			CreatedAt:   s.CreatedAt,
			Scope:       V2Scope{Kind: "branch", BranchID: s.BranchID},
			UptoMessage: s.UptoMessage,
		})
	}
	return out
}

func migrateToolPlans(in []V1ToolPlan, now time.Time) []V2ToolPlan {
	out := make([]V2ToolPlan, 0, len(in))
	for _, p := range in {
		status := normalizeV2Status(p.State)
		steps := make([]V2ToolStep, 0, len(p.Steps))
		nextStep := -1
		for i, st := range p.Steps {
			stStatus := normalizeV2Status(st.State)
			steps = append(steps, V2ToolStep{ID: st.ID, Title: st.Title, Status: stStatus})
			if nextStep < 0 && stStatus != "done" {
				nextStep = i
			}
		}
		input := p.Arguments
		if len(input) == 0 {
			input = json.RawMessage(`{}`)
		}
		plan := V2ToolPlan{
			ID:        p.ID,
			Title:     p.Title,
			CreatedAt: p.CreatedAt,
			Scope:     V2Scope{Kind: "branch", BranchID: p.BranchID},
			Status:    status,
			Input:     input,
			Steps:     steps,
		}
		if status != "done" && nextStep >= 0 {
			plan.Resume = &V2Resume{
				FromStep:   nextStep,
				Checkpoint: fmt.Sprintf("resume@%s#step-%d", p.ID, nextStep+1),
				UpdatedAt:  now.Format(time.RFC3339Nano),
			}
		}
		out = append(out, plan)
	}
	return out
}

// projectV1 renders the strict old-client view of a v2 document. Only
// session-state/1.0 known fields are emitted; v2-only structures such as
// position/scope/resume/parent/merge are flattened or omitted.
func projectV1(v2 *V2Document) *V1Document {
	p := &V1Document{
		SchemaVersion: SchemaV1,
		SessionID:     v2.Session.SessionID,
		Title:         v2.Session.Title,
		CreatedAt:     v2.Session.CreatedAt,
		UpdatedAt:     v2.Session.UpdatedAt,
	}
	for _, b := range v2.Branches {
		vb := V1Branch{ID: b.ID, Title: b.Title, CreatedAt: b.CreatedAt}
		if b.Parent != nil {
			vb.ParentID = b.Parent.BranchID
			vb.ForkMessageID = b.Parent.ForkAtMessage
		}
		if b.Merge != nil {
			vb.MergedInto = b.Merge.Into
			vb.MergeMessageID = b.Merge.AtMessage
		}
		p.Branches = append(p.Branches, vb)
	}
	for _, m := range v2.Messages {
		p.Messages = append(p.Messages, V1Message{
			ID: m.ID, Role: m.Role, Content: m.Content, CreatedAt: m.CreatedAt,
			BranchID: m.Position.BranchID, Seq: m.Position.Index + 1,
		})
	}
	for _, s := range v2.Summaries {
		p.Summaries = append(p.Summaries, V1Summary{
			ID: s.ID, Text: s.Text, CreatedAt: s.CreatedAt,
			BranchID: s.Scope.BranchID, UptoMessage: s.UptoMessage,
		})
	}
	for _, tp := range v2.ToolPlans {
		steps := make([]V1ToolStep, 0, len(tp.Steps))
		for _, st := range tp.Steps {
			steps = append(steps, V1ToolStep{ID: st.ID, Title: st.Title, State: projectV1Status(st.Status)})
		}
		args := tp.Input
		if len(args) == 0 {
			args = json.RawMessage(`{}`)
		}
		p.ToolPlans = append(p.ToolPlans, V1ToolPlan{
			ID: tp.ID, Title: tp.Title, CreatedAt: tp.CreatedAt,
			BranchID: tp.Scope.BranchID, State: projectV1Status(tp.Status),
			Arguments: args, Steps: steps,
		})
	}
	return p
}

// valueAtPath extracts a raw JSON value for paths such as
// "branches[1].graph_hint" or "client_experiments".
func valueAtPath(raw []byte, path string) (json.RawMessage, error) {
	var current any
	if err := json.Unmarshal(raw, &current); err != nil {
		return nil, err
	}
	for _, token := range strings.Split(path, ".") {
		name := token
		var indexes []int
		if bracket := strings.IndexByte(token, '['); bracket >= 0 {
			name = token[:bracket]
			rest := token[bracket:]
			for strings.HasPrefix(rest, "[") {
				close := strings.IndexByte(rest, ']')
				if close < 0 {
					return nil, fmt.Errorf("malformed path %q", path)
				}
				idx, err := strconv.Atoi(rest[1:close])
				if err != nil {
					return nil, err
				}
				indexes = append(indexes, idx)
				rest = rest[close+1:]
			}
		}
		if name != "" {
			obj, ok := current.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("path %q: expected object at %q", path, name)
			}
			current, ok = obj[name]
			if !ok {
				return nil, fmt.Errorf("path %q: missing key %q", path, name)
			}
		}
		for _, idx := range indexes {
			arr, ok := current.([]any)
			if !ok || idx < 0 || idx >= len(arr) {
				return nil, fmt.Errorf("path %q: bad index %d", path, idx)
			}
			current = arr[idx]
		}
	}
	return json.Marshal(current)
}

// buildLegacyExtensions carries source fields the judge decided to preserve
// into schema 2.0 without projecting them into the strict v1 view.
func buildLegacyExtensions(raw []byte, findings []Finding, verdicts []Verdict) []LegacyExtension {
	kindByPath := map[string]Finding{}
	for _, f := range findings {
		kindByPath[f.Path] = f
	}
	var extensions []LegacyExtension
	for _, v := range verdicts {
		if v.Decision != DecisionPreserve {
			continue
		}
		value, err := valueAtPath(raw, v.FindingPath)
		if err != nil {
			continue
		}
		kind := KindUnknownField
		if f, ok := kindByPath[v.FindingPath]; ok {
			kind = f.Kind
		}
		extensions = append(extensions, LegacyExtension{
			Path: v.FindingPath, Kind: kind, Value: value,
		})
	}
	return extensions
}
