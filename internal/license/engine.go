// Package license evaluates a citation usage request against a source
// license. The three audited dimensions (allowed uses, regional scope and
// validity window) are enforced with the Go 1.24 standard library only.
package license

import (
	"fmt"
	"time"

	"github.com/lsafjasf/20261204/licenseaudit/internal/model"
)

// Evaluation is the result of checking one usage against one license.
type Evaluation struct {
	Compliant  bool
	Violations []model.Violation
	Warnings   []string
}

// Evaluate checks citation usage against lic at auditAt. A citation is
// compliant only when every dimension passes; attribution is a warning.
func Evaluate(usage model.CitationRequest, lic model.License, auditAt time.Time) Evaluation {
	ev := Evaluation{Violations: []model.Violation{}, Warnings: []string{}}

	ev.checkValidity(lic, auditAt)
	ev.checkRegion(usage.Region, lic)
	ev.checkUses(usage.IntendedUses, lic.AllowedUses)

	if lic.RequiresAttribution {
		ev.Warnings = append(ev.Warnings,
			fmt.Sprintf("许可证 %s 要求保留署名与许可声明，引用页需标注来源及许可证链接。", lic.Name))
	}
	if lic.TermsSummary != "" {
		ev.Warnings = append(ev.Warnings, "许可条款摘要："+lic.TermsSummary)
	}
	ev.Compliant = len(ev.Violations) == 0
	return ev
}

// EvaluateReplacement re-checks a mock suggested replacement license against
// the same usage and audit instant.
func EvaluateReplacement(usage model.CitationRequest, lic model.License, auditAt time.Time) Evaluation {
	return Evaluate(usage, lic, auditAt)
}

func (e *Evaluation) checkValidity(lic model.License, auditAt time.Time) {
	loc, err := time.LoadLocation(lic.ValidityTZ)
	if err != nil || loc == nil {
		loc = time.UTC
		e.Warnings = append(e.Warnings, fmt.Sprintf("未知时区 %q，有效期按 UTC 计算", lic.ValidityTZ))
	}
	from, errFrom := time.ParseInLocation("2006-01-02", lic.ValidFrom, loc)
	toDay, errTo := time.ParseInLocation("2006-01-02", lic.ValidTo, loc)
	if errFrom != nil || errTo != nil {
		e.Violations = append(e.Violations, model.Violation{
			Kind:      model.ViolationWindowBad,
			Dimension: "validity",
			Message:   fmt.Sprintf("有效期日期无法解析（valid_from=%q valid_to=%q tz=%q）", lic.ValidFrom, lic.ValidTo, lic.ValidityTZ),
			Expected:  "YYYY-MM-DD 日历日期",
			Actual:    fmt.Sprintf("%q ~ %q", lic.ValidFrom, lic.ValidTo),
		})
		return
	}
	// The valid-to date covers the whole local calendar day; the window is
	// half-open [from 00:00, dayAfter(to) 00:00) in the license timezone.
	endExclusive := toDay.AddDate(0, 0, 1)
	at := auditAt.UTC()
	if at.Before(from.UTC()) {
		e.Violations = append(e.Violations, model.Violation{
			Kind:      model.ViolationNotEffective,
			Dimension: "validity",
			Message: fmt.Sprintf("许可证 %s 自 %s（%s）起生效，审计时点 %s 尚未进入有效期。",
				lic.Name, lic.ValidFrom, lic.ValidityTZ, auditAt.Format(time.RFC3339)),
			Expected: "审计时点 >= " + from.Format(time.RFC3339),
			Actual:   auditAt.Format(time.RFC3339),
		})
		return
	}
	if !at.Before(endExclusive.UTC()) {
		e.Violations = append(e.Violations, model.Violation{
			Kind:      model.ViolationExpired,
			Dimension: "validity",
			Message: fmt.Sprintf("许可证 %s 有效期至 %s（%s 当日结束），审计时点 %s 已超出有效期。",
				lic.Name, lic.ValidTo, lic.ValidityTZ, auditAt.Format(time.RFC3339)),
			Expected: "审计时点 < " + endExclusive.Format(time.RFC3339),
			Actual:   auditAt.Format(time.RFC3339),
		})
	}
}

func (e *Evaluation) checkRegion(region string, lic model.License) {
	allowed, reason := model.RegionAllowed(region, lic.AllowedRegions, lic.DeniedRegions)
	if allowed {
		return
	}
	e.Violations = append(e.Violations, model.Violation{
		Kind:      model.ViolationRegion,
		Dimension: "region",
		Message:   reason + fmt.Sprintf("（许可证 %s）", lic.Name),
		Expected:  "allowed=" + fmt.Sprint(lic.AllowedRegions) + " denied=" + fmt.Sprint(lic.DeniedRegions),
		Actual:    model.NormalizeRegion(region),
	})
}

func (e *Evaluation) checkUses(intended, granted []model.Use) {
	missing := model.UseAllowed(intended, granted)
	if len(missing) == 0 {
		return
	}
	e.Violations = append(e.Violations, model.Violation{
		Kind:      model.ViolationUse,
		Dimension: "use",
		Message:   fmt.Sprintf("本次引用用途 [%s] 不在许可证允许用途 [%s] 内", joinLabels(intended), joinLabels(granted)),
		Expected:  joinCodes(granted),
		Actual:    joinCodes(missing),
	})
}

func joinLabels(uses []model.Use) string {
	return model.UseLabels(uses)
}

func joinCodes(uses []model.Use) string {
	if len(uses) == 0 {
		return "(空)"
	}
	out := ""
	for i, u := range uses {
		if i > 0 {
			out += ","
		}
		out += string(u)
	}
	return out
}
