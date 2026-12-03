package template

import (
	"strings"
	"testing"

	"promptgate/internal/model"
)

func baseTemplate() model.Template {
	return model.Template{
		ID: "t1", Name: "demo", Version: "v1",
		Body: "{{#if tone == \"formal\"}}\nHi {{name}}\n{{else if refund > 0}}\nRefund {{refund}} for {{name}}\n{{/if}}",
		Variables: []model.Variable{
			{Name: "tone", Type: model.TypeEnum, Required: true, Enum: []string{"formal", "friendly"}},
			{Name: "name", Type: model.TypeString, Required: true},
			{Name: "refund", Type: model.TypeNumber, Required: false},
		},
		Examples: []model.Example{{
			ID: "ex1", Title: "formal",
			Inputs:            map[string]any{"tone": "formal", "name": "Ada", "refund": float64(12)},
			CapturedVariables: []string{"tone", "name", "refund"},
		}},
	}
}

func TestParseBranchUsage(t *testing.T) {
	a := Analyze(baseTemplate(), Options{})
	if !a.OK {
		t.Fatalf("expected valid analysis: %v", a.Issues)
	}
	if len(a.Branches) != 2 {
		t.Fatalf("want 2 branches, got %+v", a.Branches)
	}
	usage := map[string]model.VariableUsage{}
	for _, u := range a.Usage {
		usage[u.Name] = u
	}
	if len(usage["tone"].Branches) != 1 || usage["tone"].Branches[0] != "b1" {
		t.Fatalf("tone branch scope = %+v", usage["tone"])
	}
	if len(usage["refund"].Branches) != 1 || usage["refund"].Branches[0] != "b1-else" {
		t.Fatalf("refund branch scope = %+v", usage["refund"])
	}
	if len(usage["name"].Branches) != 2 {
		t.Fatalf("name should be used in both branches: %+v", usage["name"])
	}
}

func TestMissingVariableBlocks(t *testing.T) {
	tpl := baseTemplate()
	tpl.Body += "\n{{region}}"
	a := Analyze(tpl, Options{})
	if a.OK {
		t.Fatal("missing variable must block publishing")
	}
	if !hasCode(a, "missing_variable") {
		t.Fatalf("want missing_variable, got %v", a.Issues)
	}
}

func TestTypeAndStaleExamples(t *testing.T) {
	tpl := baseTemplate()
	tpl.Examples[0].Inputs["refund"] = "12"
	a := Analyze(tpl, Options{})
	if !hasCode(a, "type_mismatch") {
		t.Fatalf("want type_mismatch, got %v", a.Issues)
	}

	tpl = baseTemplate()
	tpl.Examples[0].CapturedVariables = append(tpl.Examples[0].CapturedVariables, "legacy_tone")
	tpl.Examples[0].Inputs["legacy_tone"] = "formal"
	a = Analyze(tpl, Options{Renamed: map[string]string{"legacy_tone": "tone"}})
	if !hasCode(a, "stale_example") {
		t.Fatalf("want stale_example, got %v", a.Issues)
	}
}

func TestRenameRewritesEverything(t *testing.T) {
	tpl := baseTemplate()
	res, err := Rename(tpl, "tone", "voice", "v2")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Template.Body, "tone") {
		t.Fatalf("body still references old name: %s", res.Template.Body)
	}
	if _, ok := res.Template.Examples[0].Inputs["tone"]; ok {
		t.Fatalf("example still has old key: %v", res.Template.Examples[0].Inputs)
	}
	if res.Template.Examples[0].Inputs["voice"] != "formal" {
		t.Fatalf("new key missing: %v", res.Template.Examples[0].Inputs)
	}
	if len(res.Migration.OldInputs) != 1 {
		t.Fatalf("old inputs not snapshotted: %+v", res.Migration.OldInputs)
	}
	if res.Migration.Mapping["tone"] != "voice" {
		t.Fatalf("mapping wrong: %+v", res.Migration.Mapping)
	}
	if !hasCaller(res.Migration.Checklist, "example:ex1") || !hasCaller(res.Migration.Checklist, "external") {
		t.Fatalf("caller checklist incomplete: %+v", res.Migration.Checklist)
	}

	// The old name must never silently become null: re-introducing it is a
	// blocking stale_example with no runtime fallback.
	mutated := res.Template
	mutated.Examples[0].Inputs["tone"] = "formal"
	a := Analyze(mutated, Options{Renamed: res.Migration.Mapping})
	if !hasCode(a, "stale_example") {
		t.Fatalf("old input name should be stale, got %v", a.Issues)
	}
}

func TestNestedAndChainedBranches(t *testing.T) {
	tpl := model.Template{
		ID: "n1", Name: "nested", Version: "v1",
		Body: "{{#if a}}\n{{#if b}}x{{/if}}\n{{else if c}}y\n{{else}}z {{d}}\n{{/if}}",
		Variables: []model.Variable{
			{Name: "a", Type: model.TypeBool, Required: true},
			{Name: "b", Type: model.TypeBool, Required: true},
			{Name: "c", Type: model.TypeBool, Required: true},
			{Name: "d", Type: model.TypeString, Required: true},
		},
		Examples: []model.Example{{
			ID: "n", Inputs: map[string]any{"a": true, "b": true, "c": false, "d": "z"},
		}},
	}
	parsed := Parse(tpl.Body)
	if len(parsed.Issues) != 0 {
		t.Fatalf("parse issues: %+v", parsed.Issues)
	}
	if len(parsed.Branches) != 4 {
		t.Fatalf("want b1, b2, b1-else, b1-else2; got %+v", parsed.Branches)
	}
	if parsed.Branches[1].ID != "b2" || parsed.Branches[1].Parent != "b1" {
		t.Fatalf("nested branch = %+v", parsed.Branches[1])
	}
	a := Analyze(tpl, Options{})
	usage := map[string]model.VariableUsage{}
	for _, u := range a.Usage {
		usage[u.Name] = u
	}
	if usage["d"].Branches[0] != "b1-else2" {
		t.Fatalf("d scope = %+v", usage["d"])
	}
}

func TestRootOnlyVariableUsage(t *testing.T) {
	tpl := model.Template{
		ID: "r1", Name: "root", Version: "v1",
		Body:      "Hello {{name}}",
		Variables: []model.Variable{{Name: "name", Type: model.TypeString, Required: true}},
		Examples:  []model.Example{{ID: "e", Inputs: map[string]any{"name": "Ada"}}},
	}
	a := Analyze(tpl, Options{})
	if !a.OK || len(a.Usage) != 1 {
		t.Fatalf("analysis = %+v", a)
	}
	if !a.Usage[0].Root || a.Usage[0].Branches == nil || len(a.Usage[0].Branches) != 0 {
		t.Fatalf("root usage = %+v", a.Usage[0])
	}
}

func hasCode(a model.Analysis, code string) bool {
	for _, issue := range a.Issues {
		if issue.Code == code {
			return true
		}
	}
	return false
}

func hasCaller(items []model.ChecklistItem, caller string) bool {
	for _, item := range items {
		if item.Caller == caller {
			return true
		}
	}
	return false
}
