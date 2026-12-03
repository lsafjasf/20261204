package template

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"promptgate/internal/model"
)

type Options struct {
	// Renamed maps historical variable names to their current names. Examples
	// still carrying a historical name are reported as stale, never patched.
	Renamed map[string]string
}

func Analyze(t model.Template, opt Options) model.Analysis {
	parsed := Parse(t.Body)
	issues := append([]model.Issue{}, parsed.Issues...)

	declared := map[string]model.Variable{}
	for _, v := range t.Variables {
		if _, ok := declared[v.Name]; ok {
			issues = append(issues, model.Issue{
				Severity: "error", Code: "duplicate_variable",
				Message:  "variable \"" + v.Name + "\" is declared more than once",
				Variable: v.Name,
			})
			continue
		}
		declared[v.Name] = v
		if !model.ValidVarType(v.Type) {
			issues = append(issues, model.Issue{
				Severity: "error", Code: "invalid_variable_type",
				Message:  "variable \"" + v.Name + "\" has unsupported type \"" + string(v.Type) + "\"",
				Variable: v.Name,
			})
		}
		if v.Type == model.TypeEnum && len(v.Enum) == 0 {
			issues = append(issues, model.Issue{
				Severity: "error", Code: "enum_values_missing",
				Message:  "enum variable \"" + v.Name + "\" declares no allowed values",
				Variable: v.Name,
			})
		}
		if v.Default != nil && !ValueMatches(v.Type, v.Enum, v.Default) {
			issues = append(issues, model.Issue{
				Severity: "error", Code: "default_type_mismatch",
				Message:  "default for \"" + v.Name + "\" is " + DescribeValue(v.Default) + ", expected " + string(v.Type),
				Variable: v.Name,
			})
		}
	}

	used := map[string]bool{}
	for _, ref := range parsed.Refs {
		used[ref.Name] = true
		if _, ok := declared[ref.Name]; !ok {
			issues = append(issues, model.Issue{
				Severity: "error", Code: "missing_variable",
				Message:  "template uses \"" + ref.Name + "\" but no variable declaration exists; publishing is blocked (no runtime null fallback)",
				Variable: ref.Name,
				Branch:   ref.Branch,
			})
		}
	}
	for _, v := range t.Variables {
		if !used[v.Name] {
			issues = append(issues, model.Issue{
				Severity: "warning", Code: "unused_variable",
				Message:  "variable \"" + v.Name + "\" is declared but never used in any branch",
				Variable: v.Name,
			})
		}
	}

	issues = append(issues, checkExamples(t, declared, opt)...)

	analysis := model.Analysis{
		Branches:   parsed.Branches,
		References: parsed.Refs,
		Usage:      computeUsage(t.Variables, parsed.Branches, parsed.Refs),
		Issues:     issues,
	}
	analysis.OK = true
	for _, issue := range analysis.Issues {
		if issue.Severity == "error" {
			analysis.OK = false
			break
		}
	}
	return analysis
}

func checkExamples(t model.Template, declared map[string]model.Variable, opt Options) []model.Issue {
	var issues []model.Issue
	if len(t.Examples) == 0 {
		issues = append(issues, model.Issue{
			Severity: "warning", Code: "no_examples",
			Message: "template has no examples to verify before publishing",
		})
	}
	for _, ex := range t.Examples {
		exID := ex.ID
		if exID == "" {
			exID = ex.Title
		}
		if len(ex.CapturedVariables) > 0 {
			for _, captured := range ex.CapturedVariables {
				if _, ok := declared[captured]; ok {
					continue
				}
				msg := "example \"" + exID + "\" was captured with variable \"" + captured + "\" which is no longer declared"
				if next, ok := opt.Renamed[captured]; ok {
					msg += "; rename it to \"" + next + "\" (stale example, no runtime null fallback)"
				}
				issues = append(issues, model.Issue{
					Severity: "error", Code: "stale_example",
					Message: msg, Example: exID, Variable: captured,
				})
			}
		}
		for key, value := range ex.Inputs {
			v, ok := declared[key]
			if !ok {
				msg := "example \"" + exID + "\" supplies undeclared variable \"" + key + "\""
				code := "unknown_example_variable"
				if next, renamed := opt.Renamed[key]; renamed {
					code = "stale_example"
					msg = "example \"" + exID + "\" still sends old variable \"" + key + "\"; callers must migrate to \"" + next + "\" (no runtime null fallback)"
				}
				issues = append(issues, model.Issue{
					Severity: "error", Code: code,
					Message: msg, Example: exID, Variable: key,
				})
				continue
			}
			if !ValueMatches(v.Type, v.Enum, value) {
				issues = append(issues, model.Issue{
					Severity: "error", Code: "type_mismatch",
					Message: "example \"" + exID + "\" sends " + DescribeValue(value) + " for \"" + key + "\", expected " + string(v.Type),
					Example: exID, Variable: key,
				})
			}
		}
		for _, v := range t.Variables {
			if !v.Required {
				continue
			}
			if _, ok := ex.Inputs[v.Name]; !ok {
				issues = append(issues, model.Issue{
					Severity: "error", Code: "missing_example_input",
					Message: "example \"" + exID + "\" is missing required variable \"" + v.Name + "\"",
					Example: exID, Variable: v.Name,
				})
			}
		}
	}
	return issues
}

func computeUsage(vars []model.Variable, branches []model.Branch, refs []model.Reference) []model.VariableUsage {
	labels := map[string]string{}
	for _, b := range branches {
		labels[b.ID] = b.Label
	}
	seen := map[string]*model.VariableUsage{}
	order := make([]string, 0, len(vars))
	for _, v := range vars {
		if _, ok := seen[v.Name]; ok {
			continue
		}
		seen[v.Name] = &model.VariableUsage{
			Name: v.Name, Type: v.Type, Declared: true,
			Branches: []string{}, Labels: []string{},
		}
		order = append(order, v.Name)
	}
	for _, ref := range refs {
		u, ok := seen[ref.Name]
		if !ok {
			u = &model.VariableUsage{Name: ref.Name, Branches: []string{}, Labels: []string{}}
			seen[ref.Name] = u
			order = append(order, ref.Name)
		}
		if ref.Branch == "" {
			u.Root = true
			continue
		}
		if !containsStr(u.Branches, ref.Branch) {
			u.Branches = append(u.Branches, ref.Branch)
			label := ref.Label
			if l, ok := labels[ref.Branch]; ok {
				label = l
			}
			u.Labels = append(u.Labels, ref.Branch+": "+label)
		}
	}
	out := make([]model.VariableUsage, 0, len(order))
	for _, name := range order {
		out = append(out, *seen[name])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func containsStr(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func ValueMatches(t model.VarType, enum []string, v any) bool {
	if v == nil {
		return false
	}
	switch t {
	case model.TypeString:
		_, ok := v.(string)
		return ok
	case model.TypeBool:
		_, ok := v.(bool)
		return ok
	case model.TypeNumber:
		switch n := v.(type) {
		case float64:
			return !math.IsNaN(n) && !math.IsInf(n, 0)
		case float32:
			f := float64(n)
			return !math.IsNaN(f) && !math.IsInf(f, 0)
		case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, json.Number:
			return true
		}
		return false
	case model.TypeEnum:
		s, ok := v.(string)
		if !ok {
			return false
		}
		for _, allowed := range enum {
			if s == allowed {
				return true
			}
		}
		return false
	}
	return false
}

func DescribeValue(v any) string {
	switch n := v.(type) {
	case string:
		return "string \"" + n + "\""
	case bool:
		return fmt.Sprintf("bool %v", n)
	case float64:
		if n == math.Trunc(n) {
			return fmt.Sprintf("number %d", int64(n))
		}
		return fmt.Sprintf("number %v", n)
	case int, int64, json.Number:
		return fmt.Sprintf("number %v", n)
	}
	return fmt.Sprintf("%T %v", v, v)
}

func ErrorSummary(a model.Analysis) string {
	var parts []string
	for _, issue := range a.Issues {
		if issue.Severity != "error" {
			continue
		}
		parts = append(parts, issue.Code+": "+issue.Message)
	}
	if len(parts) == 0 {
		return "ok"
	}
	return strings.Join(parts, "; ")
}
