package template

import (
	"fmt"
	"regexp"
	"strings"

	"promptgate/internal/model"
)

var validNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type RenameResult struct {
	Template  model.Template
	Migration model.Migration
}

// Rename performs a hard variable rename. Every template reference, declaration
// and example payload key is migrated. Nothing is resolved at runtime: if an old
// name survives anywhere, validation reports an error instead of substituting null.
func Rename(t model.Template, oldName, newName, version string) (RenameResult, error) {
	if !validNameRe.MatchString(newName) {
		return RenameResult{}, fmt.Errorf("new variable name %q is not a valid identifier", newName)
	}
	if oldName == newName {
		return RenameResult{}, fmt.Errorf("old and new variable names are identical")
	}
	found := false
	for _, v := range t.Variables {
		if v.Name == oldName {
			found = true
		}
		if v.Name == newName {
			return RenameResult{}, fmt.Errorf("variable %q already exists; choose a different name", newName)
		}
	}
	if !found {
		return RenameResult{}, fmt.Errorf("variable %q is not declared", oldName)
	}
	if version == "" {
		version = t.Version
	}

	upd := t
	upd.Variables = make([]model.Variable, len(t.Variables))
	copy(upd.Variables, t.Variables)
	for i := range upd.Variables {
		if upd.Variables[i].Name == oldName {
			upd.Variables[i].Name = newName
		}
	}
	upd.Body = renameBody(t.Body, oldName, newName)
	upd.Examples = make([]model.Example, len(t.Examples))
	oldInputs := make([]model.OldInput, 0, len(t.Examples))
	checklist := make([]model.ChecklistItem, 0, 8)

	for i, ex := range t.Examples {
		inputs := make(map[string]any, len(ex.Inputs))
		captured := make([]string, len(ex.CapturedVariables))
		copy(captured, ex.CapturedVariables)
		for k, v := range ex.Inputs {
			inputs[k] = v
		}
		if _, ok := inputs[oldName]; ok {
			if _, clash := inputs[newName]; clash {
				return RenameResult{}, fmt.Errorf("example %q already contains new key %q", ex.ID, newName)
			}
			inputs[newName] = inputs[oldName]
			delete(inputs, oldName)
			checklist = append(checklist, model.ChecklistItem{
				Caller:   "example:" + fallback(ex.ID, ex.Title),
				Location: fmt.Sprintf("examples[%d].inputs.%s", i, oldName),
				Action:   "Rename caller payload key to the new variable name and republish the captured example",
				OldName:  oldName, NewName: newName,
			})
		}
		for j := range captured {
			if captured[j] == oldName {
				captured[j] = newName
			}
		}
		exCopy := ex
		exCopy.Inputs = inputs
		exCopy.CapturedVariables = captured
		upd.Examples[i] = exCopy

		oldIn := make(map[string]any, len(ex.Inputs))
		for k, v := range ex.Inputs {
			oldIn[k] = v
		}
		oldInputs = append(oldInputs, model.OldInput{
			ExampleID: fallback(ex.ID, ex.Title), Title: ex.Title, Inputs: oldIn,
		})
	}

	for _, ref := range Parse(t.Body).Refs {
		if ref.Name != oldName {
			continue
		}
		loc := "root"
		if ref.Branch != "" {
			loc = "branch " + ref.Branch + " (" + ref.Label + ")"
		}
		checklist = append(checklist, model.ChecklistItem{
			Caller:   "template",
			Location: loc + " " + ref.Kind,
			Action:   "Template reference was rewritten automatically; review the branch when publishing",
			OldName:  oldName, NewName: newName,
		})
	}
	checklist = append(checklist, model.ChecklistItem{
		Caller:   "external",
		Location: "request payload / SDK callers",
		Action:   fmt.Sprintf("Replace field %q with %q. Runtime null fallback is disabled, so old callers will be rejected.", oldName, newName),
		OldName:  oldName, NewName: newName,
	})

	mig := model.Migration{
		ID:          t.ID + "@" + version + "-rename-" + oldName + "-to-" + newName,
		TemplateID:  t.ID,
		Version:     version,
		FromVersion: t.PrevVersion,
		ToVersion:   version,
		RenamedAt:   model.Now(),
		Mapping:     map[string]string{oldName: newName},
		OldInputs:   oldInputs,
		Checklist:   checklist,
	}
	mig.OldVariables = make([]model.Variable, len(t.Variables))
	copy(mig.OldVariables, t.Variables)

	analysis := Analyze(upd, Options{Renamed: mig.Mapping})
	if !analysis.OK {
		return RenameResult{}, fmt.Errorf("rename left the template invalid: %s", ErrorSummary(analysis))
	}
	return RenameResult{Template: upd, Migration: mig}, nil
}

func renameBody(body, oldName, newName string) string {
	var out strings.Builder
	for i := 0; i < len(body); {
		start := strings.Index(body[i:], "{{")
		if start == -1 {
			out.WriteString(body[i:])
			break
		}
		start += i
		out.WriteString(body[i:start])
		end := strings.Index(body[start+2:], "}}")
		if end == -1 {
			out.WriteString(body[start:])
			break
		}
		end += start + 2
		token := body[start+2 : end]
		trimmed := strings.TrimSpace(token)
		switch {
		case strings.HasPrefix(trimmed, "#if "):
			cond := strings.TrimSpace(strings.TrimPrefix(trimmed, "#if "))
			out.WriteString("{{#if " + renameCondition(cond, oldName, newName) + "}}")
		case strings.HasPrefix(trimmed, "else if "):
			cond := strings.TrimSpace(strings.TrimPrefix(trimmed, "else if "))
			out.WriteString("{{else if " + renameCondition(cond, oldName, newName) + "}}")
		case trimmed == oldName:
			out.WriteString("{{" + newName + "}}")
		default:
			out.WriteString(body[start : end+2])
		}
		i = end + 2
	}
	return out.String()
}

func renameCondition(cond, oldName, newName string) string {
	parts := quotedRe.FindAllString(cond, -1)
	clean := quotedRe.ReplaceAllString(cond, "\x00")
	if !validNameRe.MatchString(oldName) {
		return cond
	}
	re := regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_]*)`)
	clean = re.ReplaceAllStringFunc(clean, func(s string) string {
		if s == oldName {
			return newName
		}
		return s
	})
	for _, q := range parts {
		clean = strings.Replace(clean, "\x00", q, 1)
	}
	return clean
}

func fallback(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
