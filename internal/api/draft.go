package api

import (
	"fmt"
	"regexp"
	"strings"

	"promptgate/internal/model"
	"promptgate/internal/store"
)

var varNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type templatePayload struct {
	Template model.Template `json:"template"`
}

func validateDraft(t model.Template) error {
	if strings.TrimSpace(t.Name) == "" {
		return fmt.Errorf("template name is required")
	}
	if !store.ValidName(t.Version) {
		return fmt.Errorf("version %q must use only letters, digits, dot, dash or underscore", t.Version)
	}
	if strings.TrimSpace(t.Body) == "" {
		return fmt.Errorf("template body is required")
	}
	seen := map[string]bool{}
	for i, v := range t.Variables {
		if !varNameRe.MatchString(v.Name) {
			return fmt.Errorf("variable #%d has invalid name %q", i+1, v.Name)
		}
		if seen[v.Name] {
			return fmt.Errorf("variable %q is declared twice", v.Name)
		}
		seen[v.Name] = true
		if !model.ValidVarType(v.Type) {
			return fmt.Errorf("variable %q has unsupported type %q", v.Name, v.Type)
		}
	}
	for i, ex := range t.Examples {
		if ex.ID == "" && ex.Title == "" {
			return fmt.Errorf("example #%d needs an id or title", i+1)
		}
	}
	return nil
}
