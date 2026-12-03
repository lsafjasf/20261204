package plan

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"tool-discovery/internal/registry"
)

type SelectedTool struct {
	ToolID      string   `json:"toolId"`
	Capability  string   `json:"capability"`
	Version     string   `json:"version"`
	Scopes      []string `json:"scopes"`
	Fingerprint string   `json:"fingerprint"`
}

type PendingPlan struct {
	PlanID     string         `json:"planId"`
	TaskID     string         `json:"taskId"`
	Status     string         `json:"status"`
	CreatedAt  string         `json:"createdAt"`
	IntentText string         `json:"intentText"`
	Selections []SelectedTool `json:"selections"`
	ReplayOnly bool           `json:"replayOnly"`
	Executed   bool           `json:"executed"`
}

type Readback struct {
	Plan    *PendingPlan `json:"plan"`
	Valid   bool         `json:"valid"`
	Reasons []string     `json:"reasons,omitempty"`
}

const StatusPendingConfirmation = "pending_confirmation"

func Build(planID, taskID, intentText string, picks []SelectedTool) PendingPlan {
	return PendingPlan{
		PlanID:     planID,
		TaskID:     taskID,
		Status:     StatusPendingConfirmation,
		CreatedAt:  time.Now().UTC().Format(time.RFC3339),
		IntentText: intentText,
		Selections: picks,
		ReplayOnly: true,
		Executed:   false,
	}
}

func NewSelection(tool registry.Tool, capability string) SelectedTool {
	return SelectedTool{
		ToolID:      tool.ID,
		Capability:  capability,
		Version:     tool.Version,
		Scopes:      append([]string(nil), tool.RequiredScopes...),
		Fingerprint: tool.Fingerprint(),
	}
}

func Save(dir string, pending PendingPlan) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create plan dir: %w", err)
	}
	path := filepath.Join(dir, pending.PlanID+".json")
	data, err := json.MarshalIndent(pending, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal plan: %w", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", fmt.Errorf("write plan: %w", err)
	}
	return path, nil
}

func Read(path string) (*PendingPlan, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read plan: %w", err)
	}
	var pending PendingPlan
	if err := json.Unmarshal(data, &pending); err != nil {
		return nil, fmt.Errorf("decode plan: %w", err)
	}
	return &pending, nil
}

func Verify(pending *PendingPlan, reg *registry.Registry) Readback {
	result := Readback{Plan: pending, Valid: true}
	for _, selection := range pending.Selections {
		tool, ok := reg.Find(selection.ToolID)
		if !ok {
			result.Valid = false
			result.Reasons = append(result.Reasons, "tool removed from registry: "+selection.ToolID)
			continue
		}
		if tool.Version != selection.Version {
			result.Valid = false
			result.Reasons = append(result.Reasons, fmt.Sprintf(
				"tool %s version changed: %s -> %s",
				selection.ToolID, selection.Version, tool.Version))
		}
		current := tool.Fingerprint()
		if current != selection.Fingerprint {
			result.Valid = false
			result.Reasons = append(result.Reasons, "tool "+selection.ToolID+" permission/version fingerprint changed")
		}
		if !tool.CapabilitySet()[selection.Capability] {
			result.Valid = false
			result.Reasons = append(result.Reasons, "tool "+selection.ToolID+" no longer provides "+selection.Capability)
		}
	}
	if pending.Executed {
		result.Valid = false
		result.Reasons = append(result.Reasons, errors.New("plan was executed, discovery recommendations are consumed").Error())
	}
	return result
}
