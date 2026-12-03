package mask

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"

	"privacygate/internal/policy"
)

// Engine applies one policy's field and content rules to request/response data.
type Engine struct {
	patterns map[string]*regexp.Regexp
}

// NewEngine precompiles every content pattern of the policy.
func NewEngine(p policy.Policy) (*Engine, error) {
	e := &Engine{patterns: map[string]*regexp.Regexp{}}
	for _, c := range p.Patterns {
		re, err := regexp.Compile(c.Regex)
		if err != nil {
			return nil, fmt.Errorf("pattern %q: %w", c.Name, err)
		}
		e.patterns[c.Name] = re
	}
	return e, nil
}

// SanitizeRequest masks structured fields, then scans free-form message text.
// Any block hit, missing required field or unknown mode makes the report fail,
// meaning callers must stop and never invoke the model.
func (e *Engine) SanitizeRequest(p policy.Policy, payload map[string]any) Report {
	report := Report{OK: true, Policy: p.SnapshotOf()}

	rules := map[string]policy.FieldRule{}
	for _, rule := range p.Fields {
		rules[rule.FieldPath] = rule
	}
	for path, rule := range rules {
		value, exists := lookupPath(payload, path)
		if !exists {
			if rule.Required {
				report.fail("required field %q is missing", path)
			}
			continue
		}
		str, ok := value.(string)
		if !ok {
			report.fail("field %q must be a string", path)
			continue
		}
		if str == "" {
			if rule.Required && !rule.AllowEmpty {
				report.fail("required field %q is empty", path)
			}
			continue
		}
		masked, blocked := applyMode(rule.Mode, str)
		if blocked {
			report.fail("field %q blocked by policy mode %q", path, rule.Mode)
			continue
		}
		_ = setPath(payload, path, masked)
		report.addHit(Hit{Source: "field", Name: path, Mode: string(rule.Mode), Count: 1})
	}

	messageTexts(payload, func(content *string) {
		e.scanText(p, content, &report)
	})
	return report
}

// ScanResponse re-checks model output for sensitive data and masks it in place.
func (e *Engine) ScanResponse(p policy.Policy, text *string) Report {
	report := Report{OK: true, Policy: p.SnapshotOf()}
	if text == nil {
		return report
	}
	e.scanText(p, text, &report)
	return report
}

func (e *Engine) scanText(p policy.Policy, text *string, report *Report) {
	for _, c := range p.Patterns {
		re := e.patterns[c.Name]
		if re == nil {
			continue
		}
		matches := re.FindAllString(*text, -1)
		if len(matches) == 0 {
			continue
		}
		if c.Mode == policy.MaskBlock {
			report.fail("content pattern %q blocked %d occurrence(s)", c.Name, len(matches))
			continue
		}
		*text = re.ReplaceAllStringFunc(*text, func(match string) string {
			out, _ := applyMode(c.Mode, match)
			return out
		})
		report.addHit(Hit{Source: "content", Name: c.Name, Mode: string(c.Mode), Count: len(matches)})
	}
}

func applyMode(mode policy.MaskMode, value string) (out string, blocked bool) {
	switch mode {
	case policy.MaskBlock:
		return "", true
	case policy.MaskRedact:
		return "[REDACTED]", false
	case policy.MaskHash:
		sum := sha256.Sum256([]byte(value))
		return "sha256:" + hex.EncodeToString(sum[:])[:16], false
	case policy.MaskPartial:
		return partialMask(value), false
	default:
		return "", true
	}
}

func partialMask(value string) string {
	runes := []rune(value)
	switch n := len(runes); {
	case n == 0:
		return value
	case n <= 2:
		return strings.Repeat("*", n)
	case n <= 6:
		return string(runes[:1]) + strings.Repeat("*", n-2) + string(runes[n-1:])
	default:
		return string(runes[:3]) + strings.Repeat("*", n-6) + string(runes[n-3:])
	}
}
