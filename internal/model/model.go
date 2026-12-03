package model

import "time"

type VarType string

const (
	TypeString VarType = "string"
	TypeNumber VarType = "number"
	TypeBool   VarType = "bool"
	TypeEnum   VarType = "enum"
)

func ValidVarType(t VarType) bool {
	switch t {
	case TypeString, TypeNumber, TypeBool, TypeEnum:
		return true
	}
	return false
}

type Variable struct {
	Name        string   `json:"name"`
	Type        VarType  `json:"type"`
	Required    bool     `json:"required"`
	Default     any      `json:"default,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	Description string   `json:"description,omitempty"`
}

type Branch struct {
	ID        string   `json:"id"`
	Parent    string   `json:"parent,omitempty"`
	Condition string   `json:"condition"`
	Label     string   `json:"label"`
	Depth     int      `json:"depth"`
	Variables []string `json:"variables"`
}

type Reference struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Branch string `json:"branch,omitempty"`
	Label  string `json:"label,omitempty"`
}

type VariableUsage struct {
	Name     string   `json:"name"`
	Type     VarType  `json:"type"`
	Declared bool     `json:"declared"`
	Branches []string `json:"branches"`
	Labels   []string `json:"labels"`
	Root     bool     `json:"root"`
}

type Example struct {
	ID                string         `json:"id"`
	Title             string         `json:"title"`
	Inputs            map[string]any `json:"inputs"`
	CapturedVariables []string       `json:"capturedVariables,omitempty"`
	UpdatedAt         string         `json:"updatedAt,omitempty"`
}

type Template struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Version     string     `json:"version"`
	PrevVersion string     `json:"prevVersion,omitempty"`
	Body        string     `json:"body"`
	Variables   []Variable `json:"variables"`
	Examples    []Example  `json:"examples"`
	UpdatedAt   string     `json:"updatedAt,omitempty"`
}

type Issue struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Message  string `json:"message"`
	Variable string `json:"variable,omitempty"`
	Example  string `json:"example,omitempty"`
	Branch   string `json:"branch,omitempty"`
}

type Analysis struct {
	Branches   []Branch        `json:"branches"`
	References []Reference     `json:"references"`
	Usage      []VariableUsage `json:"usage"`
	Issues     []Issue         `json:"issues"`
	OK         bool            `json:"ok"`
}

type Check struct {
	Code    string `json:"code"`
	Passed  bool   `json:"passed"`
	Message string `json:"message"`
}

type Release struct {
	TemplateID  string          `json:"templateId"`
	Name        string          `json:"name"`
	Version     string          `json:"version"`
	PrevVersion string          `json:"prevVersion,omitempty"`
	Body        string          `json:"body"`
	Variables   []Variable      `json:"variables"`
	Branches    []Branch        `json:"branches"`
	Usage       []VariableUsage `json:"usage"`
	Examples    []Example       `json:"examples"`
	Checks      []Check         `json:"checks"`
	PublishedAt string          `json:"publishedAt"`
}

type ChecklistItem struct {
	Caller   string `json:"caller"`
	Location string `json:"location"`
	Action   string `json:"action"`
	OldName  string `json:"oldName"`
	NewName  string `json:"newName"`
}

type OldInput struct {
	ExampleID string         `json:"exampleId"`
	Title     string         `json:"title"`
	Inputs    map[string]any `json:"inputs"`
}

type Migration struct {
	ID           string            `json:"id"`
	TemplateID   string            `json:"templateId"`
	Version      string            `json:"version"`
	FromVersion  string            `json:"fromVersion"`
	ToVersion    string            `json:"toVersion"`
	RenamedAt    string            `json:"renamedAt"`
	Mapping      map[string]string `json:"mapping"`
	OldVariables []Variable        `json:"oldVariables"`
	OldInputs    []OldInput        `json:"oldInputs"`
	Checklist    []ChecklistItem   `json:"checklist"`
}

func Now() string {
	return time.Now().UTC().Format(time.RFC3339)
}
