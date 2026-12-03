package license_test

import (
	"strings"
	"testing"
	"time"

	"github.com/lsafjasf/20261204/licenseaudit/internal/license"
	"github.com/lsafjasf/20261204/licenseaudit/internal/model"
)

var auditAt = time.Date(2026, 12, 4, 2, 0, 0, 0, time.UTC)

func baseUsage() model.CitationRequest {
	return model.CitationRequest{
		ID: "CIT-T", Region: "CN",
		IntendedUses: []model.Use{model.UseCitation, model.UseEducation},
	}
}

func globalBSD() model.License {
	return model.License{
		LicenseID: "BSD", Name: "BSD-3",
		AllowedUses:    model.AllUses,
		AllowedRegions: []string{"GLOBAL"},
		ValidFrom:      "2025-02-11", ValidTo: "2099-12-31", ValidityTZ: "UTC",
		RequiresAttribution: true,
	}
}

func TestCompliantGlobalLicense(t *testing.T) {
	ev := license.Evaluate(baseUsage(), globalBSD(), auditAt)
	if !ev.Compliant {
		t.Fatalf("expected compliant, got violations: %+v", ev.Violations)
	}
	if len(ev.Warnings) == 0 {
		t.Fatal("attribution license should produce a warning")
	}
}

func TestUseConflictCollectsMissingUses(t *testing.T) {
	lic := globalBSD()
	lic.AllowedUses = []model.Use{model.UseResearch, model.UseEducation, model.UseCitation}
	usage := baseUsage()
	usage.IntendedUses = []model.Use{model.UseCommercial, model.UseModification}
	ev := license.Evaluate(usage, lic, auditAt)
	if ev.Compliant {
		t.Fatal("expected use conflict")
	}
	var found bool
	for _, v := range ev.Violations {
		if v.Kind == model.ViolationUse {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing use violation in %+v", ev.Violations)
	}
}

func TestRegionDeniedAndBlocMatch(t *testing.T) {
	lic := globalBSD()
	lic.AllowedRegions = nil
	lic.DeniedRegions = []string{"CN"}
	ev := license.Evaluate(baseUsage(), lic, auditAt)
	if ev.Compliant {
		t.Fatal("CN must be denied")
	}
	if ev.Violations[0].Kind != model.ViolationRegion {
		t.Fatalf("expected region violation, got %+v", ev.Violations[0])
	}

	eu := globalBSD()
	eu.AllowedRegions = []string{"EU", "EEA"}
	cn := baseUsage()
	cn.Region = "CN"
	if ev := license.Evaluate(cn, eu, auditAt); ev.Compliant {
		t.Fatal("CN outside EU scope must conflict")
	}
	eea := baseUsage()
	eea.Region = "EEA"
	if ev := license.Evaluate(eea, eu, auditAt); !ev.Compliant {
		t.Fatalf("EEA should match EU bloc, violations %+v", ev.Violations)
	}
}

func TestValidityWindowTimezoneBoundaries(t *testing.T) {
	lic := model.License{
		Name: "tz-window", AllowedUses: model.AllUses, AllowedRegions: []string{"GLOBAL"},
		ValidFrom: "2025-01-01", ValidTo: "2025-11-30", ValidityTZ: "Asia/Shanghai",
	}
	// 2025-11-30 23:00 +08 == 15:00 UTC: still inside the valid-to calendar day.
	inside := time.Date(2025, 11, 30, 15, 0, 0, 0, time.UTC)
	if ev := license.Evaluate(baseUsage(), lic, inside); !ev.Compliant {
		t.Fatalf("expected inside validity window, got %+v", ev.Violations)
	}
	// 2025-11-30 16:00 UTC == 2025-12-01 00:00 +08: window ended.
	after := time.Date(2025, 11, 30, 16, 0, 0, 0, time.UTC)
	ev := license.Evaluate(baseUsage(), lic, after)
	if ev.Compliant || ev.Violations[0].Kind != model.ViolationExpired {
		t.Fatalf("expected expired at boundary, got compliant=%v violations=%+v", ev.Compliant, ev.Violations)
	}
	// Audit at the seeded reference date is long after expiry.
	ev = license.Evaluate(baseUsage(), lic, auditAt)
	if ev.Compliant || ev.Violations[0].Kind != model.ViolationExpired {
		t.Fatalf("expected expired at reference, got %+v", ev.Violations)
	}
}

func TestNotYetEffective(t *testing.T) {
	lic := globalBSD()
	lic.ValidFrom = "2027-01-01"
	lic.ValidTo = "2028-12-31"
	ev := license.Evaluate(baseUsage(), lic, auditAt)
	if ev.Compliant || ev.Violations[0].Kind != model.ViolationNotEffective {
		t.Fatalf("expected not-effective, got %+v", ev.Violations)
	}
	effective := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if ev := license.Evaluate(baseUsage(), lic, effective); !ev.Compliant {
		t.Fatalf("expected effective at start instant, got %+v", ev.Violations)
	}
}

func TestUnknownTimezoneFallsBackToUTCWithWarning(t *testing.T) {
	lic := globalBSD()
	lic.ValidityTZ = "Not/AZone"
	ev := license.Evaluate(baseUsage(), lic, auditAt)
	if !ev.Compliant {
		t.Fatalf("bad timezone should warn not fail, got %+v", ev.Violations)
	}
	found := false
	for _, w := range ev.Warnings {
		if strings.Contains(w, "未知时区") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected unknown-tz warning, got %v", ev.Warnings)
	}
}

func TestInvalidDateWindowProducesViolation(t *testing.T) {
	lic := globalBSD()
	lic.ValidFrom = "2026/01/01"
	ev := license.Evaluate(baseUsage(), lic, auditAt)
	if ev.Compliant || ev.Violations[0].Kind != model.ViolationWindowBad {
		t.Fatalf("expected window-invalid, got %+v", ev.Violations)
	}
}
