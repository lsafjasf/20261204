package manifest

import "time"

const (
	APIVersion = "promptdeploy/v1"
	Kind       = "PromptDeployment"
)

// Manifest is the single deployment checklist shared by publish and rollback.
type Manifest struct {
	APIVersion string    `json:"apiVersion"`
	Kind       string    `json:"kind"`
	Metadata   Metadata  `json:"metadata"`
	Spec       Spec      `json:"spec"`
	ManifestID string    `json:"manifestId,omitempty"`
	CreatedAt  time.Time `json:"createdAt,omitempty"`
}

type Metadata struct {
	Name        string            `json:"name"`
	Version     string            `json:"version"`
	Owners      []string          `json:"owners"`
	Description string            `json:"description,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`
}

type Spec struct {
	Prompt         PromptRef   `json:"prompt"`
	Model          ModelRef    `json:"model"`
	Tools          []ToolRef   `json:"tools"`
	Schemas        []SchemaRef `json:"schemas"`
	EvalThresholds []Threshold `json:"evalThresholds"`
}

type PromptRef struct {
	Name         string   `json:"name"`
	Version      string   `json:"version"`
	TemplatePath string   `json:"templatePath"`
	TemplateHash string   `json:"templateHash"`
	Variables    []string `json:"variables,omitempty"`
}

type ModelRef struct {
	Provider   string             `json:"provider"`
	Name       string             `json:"name"`
	Version    string             `json:"version"`
	Parameters map[string]float64 `json:"parameters,omitempty"`
}

type ToolRef struct {
	Name     string   `json:"name"`
	Version  string   `json:"version"`
	Hash     string   `json:"hash"`
	Endpoint string   `json:"endpoint,omitempty"`
	Scopes   []string `json:"scopes,omitempty"`
}

type SchemaRef struct {
	Name       string `json:"name"`
	Version    string `json:"version"`
	SchemaPath string `json:"schemaPath"`
	Hash       string `json:"hash"`
}

// Threshold is one evaluation gate. Exactly one of Min/Max must be set.
type Threshold struct {
	Metric string   `json:"metric"`
	Min    *float64 `json:"min,omitempty"`
	Max    *float64 `json:"max,omitempty"`
}

// Registry mirrors configs/registry.json: every dependency a manifest may
// reference, with the versions/hashes that are allowed in this environment.
type Registry struct {
	Prompts   []RegistryEntry  `json:"prompts"`
	Models    []ModelEntry     `json:"models"`
	Tools     []RegistryEntry  `json:"tools"`
	Schemas   []RegistryEntry  `json:"schemas"`
	Threshold []MetricBoundary `json:"thresholds"`
}

type RegistryEntry struct {
	Name    string   `json:"name"`
	Version string   `json:"version"`
	Hash    string   `json:"hash"`
	Path    string   `json:"path,omitempty"`
	Scopes  []string `json:"scopes,omitempty"`
}

type ModelEntry struct {
	Provider      string             `json:"provider"`
	Name          string             `json:"name"`
	Version       string             `json:"version"`
	MaxParameters map[string]float64 `json:"maxParameters,omitempty"`
}

type MetricBoundary struct {
	Metric string   `json:"metric"`
	Min    *float64 `json:"min,omitempty"`
	Max    *float64 `json:"max,omitempty"`
}

// Issue describes one validation failure.
type Issue struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func (i Issue) Error() string { return i.field() + ": " + i.Message }

func (i Issue) field() string {
	if i.Field == "" {
		return "manifest"
	}
	return i.Field
}
