package mockreplay

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"tool-discovery/internal/registry"
)

type Recording struct {
	ToolID     string          `json:"toolId"`
	Capability string          `json:"capability"`
	Contract   string          `json:"contract"`
	Replayed   bool            `json:"replayed"`
	Payload    json.RawMessage `json:"payload"`
}

type Replayer struct {
	baseDir string
}

func New(baseDir string) *Replayer {
	return &Replayer{baseDir: baseDir}
}

func (r *Replayer) Replay(tool registry.Tool, capability string) (Recording, error) {
	if !tool.CapabilitySet()[capability] {
		return Recording{}, fmt.Errorf("tool %s does not provide capability %s", tool.ID, capability)
	}
	path := filepath.Join(r.baseDir, tool.OutputContract.SamplePath)
	raw, err := os.ReadFile(path)
	if err != nil {
		return Recording{}, fmt.Errorf("read mock recording: %w", err)
	}
	if !json.Valid(raw) {
		return Recording{}, fmt.Errorf("mock recording %s is not valid JSON", path)
	}
	return Recording{
		ToolID:     tool.ID,
		Capability: capability,
		Contract:   tool.OutputContract.Schema + "#" + tool.OutputContract.Version,
		Replayed:   true,
		Payload:    json.RawMessage(raw),
	}, nil
}
