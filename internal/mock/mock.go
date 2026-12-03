package mock

import (
	"fmt"

	"promptgate/internal/model"
	"promptgate/internal/template"
)

type Result struct {
	Scenario    string         `json:"scenario"`
	Description string         `json:"description"`
	Template    model.Template `json:"template"`
	Analysis    model.Analysis `json:"analysis"`
	Mock        bool           `json:"mock"`
}

// Simulate clones the draft and injects a failure locally. The stored draft is
// never modified, so the publish page can replay these checks safely.
func Simulate(t model.Template, scenario string, renamed map[string]string) (Result, error) {
	clone := cloneTemplate(t)
	var desc string
	switch scenario {
	case "missing_variable":
		name := "unregistered_region"
		clone.Body += "\nRegion: {{" + name + "}}\n"
		desc = fmt.Sprintf("injected a template reference to undeclared variable %q", name)
	case "stale_example":
		old := "legacy_tone"
		for name := range renamed {
			old = name
			break
		}
		ex := &clone.Examples[0]
		if ex.Inputs == nil {
			ex.Inputs = map[string]any{}
		}
		ex.Inputs[old] = "formal"
		ex.CapturedVariables = append(ex.CapturedVariables, old)
		desc = fmt.Sprintf("injected old variable %q into example %q without renaming it", old, ex.ID)
	case "type_mismatch":
		ex := &clone.Examples[0]
		for _, v := range clone.Variables {
			if v.Type == model.TypeNumber {
				ex.Inputs[v.Name] = "not-a-number"
				desc = fmt.Sprintf("injected a string value for number variable %q in example %q", v.Name, ex.ID)
				break
			}
		}
		if desc == "" {
			for _, v := range clone.Variables {
				if v.Type == model.TypeString {
					ex.Inputs[v.Name] = 42
					desc = fmt.Sprintf("injected a number value for string variable %q in example %q", v.Name, ex.ID)
					break
				}
			}
		}
		if desc == "" {
			return Result{}, fmt.Errorf("template has no variable suitable for a type mismatch mock")
		}
	default:
		return Result{}, fmt.Errorf("unknown mock scenario %q (want missing_variable, stale_example or type_mismatch)", scenario)
	}
	analysis := template.Analyze(clone, template.Options{Renamed: renamed})
	return Result{
		Scenario: scenario, Description: desc, Template: clone, Analysis: analysis, Mock: true,
	}, nil
}

func cloneTemplate(t model.Template) model.Template {
	out := t
	out.Variables = make([]model.Variable, len(t.Variables))
	copy(out.Variables, t.Variables)
	out.Examples = make([]model.Example, len(t.Examples))
	for i, ex := range t.Examples {
		inputs := make(map[string]any, len(ex.Inputs))
		for k, v := range ex.Inputs {
			inputs[k] = v
		}
		ex.Inputs = inputs
		ex.CapturedVariables = append([]string(nil), ex.CapturedVariables...)
		out.Examples[i] = ex
	}
	return out
}
