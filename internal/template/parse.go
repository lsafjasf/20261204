package template

import (
	"fmt"
	"regexp"
	"strings"

	"promptgate/internal/model"
)

var (
	identRe  = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)
	quotedRe = regexp.MustCompile(`"[^"]*"|'[^']*'`)
)

type ifFrame struct {
	branchID  string
	elseCount int
	seenFinal bool
	parent    string
	depth     int
}

type ParseResult struct {
	Branches []model.Branch
	Refs     []model.Reference
	Issues   []model.Issue
}

func (p *ParseResult) currentBranch(stack []ifFrame) (string, string) {
	if len(stack) == 0 {
		return "", ""
	}
	top := stack[len(stack)-1]
	if top.elseCount > 0 {
		return elseID(top.branchID, top.elseCount), "else"
	}
	return top.branchID, "if"
}

func elseID(base string, n int) string {
	if n == 1 {
		return base + "-else"
	}
	return fmt.Sprintf("%s-else%d", base, n)
}

func Parse(body string) ParseResult {
	result := ParseResult{}
	stack := make([]ifFrame, 0, 8)
	branchSeq := 0

	for i := 0; i < len(body); {
		start := strings.Index(body[i:], "{{")
		if start == -1 {
			break
		}
		start += i
		end := strings.Index(body[start+2:], "}}")
		if end == -1 {
			result.Issues = append(result.Issues, model.Issue{
				Severity: "error", Code: "unclosed_tag",
				Message: "template tag opened at offset " + fmt.Sprint(start) + " is never closed",
			})
			break
		}
		end += start + 2
		token := strings.TrimSpace(body[start+2 : end])
		i = end + 2

		curID, curLabel := result.currentBranch(stack)
		switch {
		case strings.HasPrefix(token, "#if "):
			cond := strings.TrimSpace(strings.TrimPrefix(token, "#if "))
			if cond == "" {
				result.Issues = append(result.Issues, model.Issue{
					Severity: "error", Code: "empty_condition",
					Message: "an #if branch has an empty condition",
				})
				continue
			}
			branchSeq++
			id := fmt.Sprintf("b%d", branchSeq)
			b := model.Branch{
				ID: id, Parent: curID, Condition: cond,
				Label: "if " + cond, Depth: len(stack),
				Variables: conditionVariables(cond),
			}
			result.Branches = append(result.Branches, b)
			stack = append(stack, ifFrame{branchID: id, parent: curID, depth: len(stack)})
		case token == "else" || strings.HasPrefix(token, "else if "):
			if len(stack) == 0 {
				result.Issues = append(result.Issues, model.Issue{
					Severity: "error", Code: "orphan_else",
					Message: "{{else}} appears outside of an #if block",
				})
				continue
			}
			top := &stack[len(stack)-1]
			if token == "else" && top.seenFinal {
				result.Issues = append(result.Issues, model.Issue{
					Severity: "error", Code: "duplicate_else",
					Message: "an #if block may only contain one {{else}} branch",
				})
				continue
			}
			if top.seenFinal {
				result.Issues = append(result.Issues, model.Issue{
					Severity: "error", Code: "else_after_final",
					Message: "{{else if}} cannot appear after the final {{else}} branch",
				})
				continue
			}
			if token == "else" {
				top.seenFinal = true
			}
			parent := top.branchID
			if top.elseCount > 0 {
				parent = elseID(top.branchID, top.elseCount)
			}
			top.elseCount++
			id := elseID(top.branchID, top.elseCount)
			cond := "else"
			label := "else"
			var condVars []string
			if strings.HasPrefix(token, "else if ") {
				cond = strings.TrimSpace(strings.TrimPrefix(token, "else if "))
				label = "else if " + cond
				condVars = conditionVariables(cond)
			}
			result.Branches = append(result.Branches, model.Branch{
				ID: id, Parent: parent, Condition: cond,
				Label: label, Depth: top.depth + 1, Variables: condVars,
			})
			for _, v := range condVars {
				result.Refs = append(result.Refs, model.Reference{
					Name: v, Kind: "condition", Branch: id, Label: label,
				})
			}
		case token == "/if":
			if len(stack) == 0 {
				result.Issues = append(result.Issues, model.Issue{
					Severity: "error", Code: "orphan_close",
					Message: "{{/if}} appears without a matching #if",
				})
				continue
			}
			stack = stack[:len(stack)-1]
		case strings.HasPrefix(token, "#"):
			result.Issues = append(result.Issues, model.Issue{
				Severity: "error", Code: "unsupported_tag",
				Message: "unsupported block tag: {{" + token + "}}",
			})
		default:
			if !identRe.MatchString(token) || quotedRe.MatchString(token) {
				result.Issues = append(result.Issues, model.Issue{
					Severity: "error", Code: "invalid_variable_tag",
					Message:  "invalid variable tag: {{" + token + "}}",
					Variable: token,
				})
				continue
			}
			result.Refs = append(result.Refs, model.Reference{
				Name: token, Kind: "interpolation", Branch: curID, Label: curLabel,
			})
		}
		// Condition identifiers also count as references for the branch itself.
		if strings.HasPrefix(token, "#if ") {
			last := result.Branches[len(result.Branches)-1]
			for _, v := range last.Variables {
				result.Refs = append(result.Refs, model.Reference{
					Name: v, Kind: "condition", Branch: last.ID, Label: last.Label,
				})
			}
		}
	}

	if len(stack) > 0 {
		for _, f := range stack {
			result.Issues = append(result.Issues, model.Issue{
				Severity: "error", Code: "unclosed_branch",
				Message: "branch " + f.branchID + " is missing {{/if}}",
				Branch:  f.branchID,
			})
		}
	}
	return result
}

func conditionVariables(cond string) []string {
	clean := quotedRe.ReplaceAllString(cond, "")
	raw := identRe.FindAllString(clean, -1)
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, name := range raw {
		switch name {
		case "and", "or", "not", "true", "false", "null", "nil", "else", "if":
			continue
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}
