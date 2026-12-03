package samples

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
)

//go:embed samples/*.json
var sampleFS embed.FS

// Expectation is the replay assertion attached to a fixed sample.
type Expectation struct {
	OK            bool     `json:"ok"`
	Blocked       bool     `json:"blocked"`
	AnomalyFields []string `json:"anomaly_fields,omitempty"`
	FinishReason  string   `json:"finish_reason,omitempty"`
	ToolCalls     int      `json:"tool_calls,omitempty"`
	Citations     int      `json:"citations,omitempty"`
	ErrorCode     string   `json:"error_code,omitempty"`
}

// Sample is one versioned provider compatibility fixture.
type Sample struct {
	ID          string          `json:"id"`
	Provider    string          `json:"provider"`
	Description string          `json:"description"`
	AdapterMin  string          `json:"adapter_min_version"`
	File        string          `json:"file"`
	Expect      Expectation     `json:"expect"`
	Payload     json.RawMessage `json:"-"`
}

// Manifest is the embedded compatibility catalog.
type Manifest struct {
	Version string   `json:"version"`
	Samples []Sample `json:"samples"`
}

// Load reads the embedded manifest and every referenced payload.
func Load() (*Manifest, error) {
	manifestRaw, err := sampleFS.ReadFile("samples/manifest.json")
	if err != nil {
		return nil, err
	}
	var manifest Manifest
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		return nil, err
	}
	for index := range manifest.Samples {
		sample := &manifest.Samples[index]
		payload, err := sampleFS.ReadFile("samples/" + sample.File)
		if err != nil {
			return nil, fmt.Errorf("sample %q: %w", sample.ID, err)
		}
		if !json.Valid(payload) {
			return nil, fmt.Errorf("sample %q: payload is not valid JSON", sample.ID)
		}
		sample.Payload = payload
	}
	return &manifest, nil
}

// FS exposes the embedded files, mainly for the local mock server.
func FS() fs.FS {
	sub, err := fs.Sub(sampleFS, "samples")
	if err != nil {
		panic(err)
	}
	return sub
}

// ByProvider returns samples grouped by provider name.
func ByProvider(manifest *Manifest) map[string][]Sample {
	grouped := map[string][]Sample{}
	for _, sample := range manifest.Samples {
		grouped[sample.Provider] = append(grouped[sample.Provider], sample)
	}
	return grouped
}
