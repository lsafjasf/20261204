package discovery

import (
	"path/filepath"
	"runtime"
	"testing"

	"tool-discovery/internal/registry"
)

func loadTestRegistry(t *testing.T) *registry.Registry {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..")
	reg, err := registry.Load(filepath.Join(root, "data", "registry.json"))
	if err != nil {
		t.Fatalf("load registry: %v", err)
	}
	return reg
}

func intPtr(value int) *int { return &value }

func TestMatchByKeywordFindsConflictGroup(t *testing.T) {
	reg := loadTestRegistry(t)
	report := Match(reg, Intent{TaskID: "t1", Text: "查询天气 forecast"})

	if len(report.Candidates) != 2 {
		t.Fatalf("expected 2 weather candidates, got %d", len(report.Candidates))
	}
	if len(report.ConflictGroups) != 1 {
		t.Fatalf("expected 1 conflict group, got %d", len(report.ConflictGroups))
	}
	group := report.ConflictGroups[0]
	if group.Capability != "weather.forecast" {
		t.Fatalf("unexpected capability: %s", group.Capability)
	}
	if len(group.Candidates) != 2 {
		t.Fatalf("expected 2 side-by-side candidates, got %d", len(group.Candidates))
	}
}

func TestMatchByExplicitCapability(t *testing.T) {
	reg := loadTestRegistry(t)
	report := Match(reg, Intent{TaskID: "t2", Capabilities: []string{"image.generate"}})

	ids := make(map[string]bool)
	for _, candidate := range report.Candidates {
		ids[candidate.Tool.ID] = true
	}
	if !ids["image-dreambrush"] || !ids["image-pixelmint"] {
		t.Fatalf("expected both image tools, got %v", ids)
	}
	if len(report.ConflictGroups) != 1 {
		t.Fatalf("expected image conflict group, got %d", len(report.ConflictGroups))
	}
}

func TestBudgetConstraintBlocksCandidate(t *testing.T) {
	reg := loadTestRegistry(t)
	report := Match(reg, Intent{
		TaskID:         "t3",
		Text:           "weather",
		MaxCostPerCall: intPtr(3),
	})

	var blocked *Candidate
	for i := range report.Candidates {
		if report.Candidates[i].Tool.ID == "weather-helium" {
			blocked = &report.Candidates[i]
		}
	}
	if blocked == nil || len(blocked.BlockedReasons) == 0 {
		t.Fatal("expected weather-helium to be blocked by budget")
	}
	if len(report.ConflictGroups) != 0 {
		t.Fatalf("blocked candidates must not form conflict groups, got %d", len(report.ConflictGroups))
	}
}

func TestLatencyAndScopeConstraints(t *testing.T) {
	reg := loadTestRegistry(t)
	report := Match(reg, Intent{
		TaskID:        "t4",
		Text:          "send email 发送邮件",
		MaxP95Millis:  intPtr(700),
		GrantedScopes: []string{"mail:send"},
	})

	for _, candidate := range report.Candidates {
		switch candidate.Tool.ID {
		case "mail-relay":
			if len(candidate.BlockedReasons) != 0 {
				t.Fatalf("mail-relay should pass, got %v", candidate.BlockedReasons)
			}
		case "mail-courier":
			if len(candidate.BlockedReasons) == 0 {
				t.Fatal("mail-courier should be blocked by latency and scopes")
			}
		}
	}
}

func TestNoMatchReturnsEmptyReport(t *testing.T) {
	reg := loadTestRegistry(t)
	report := Match(reg, Intent{TaskID: "t5", Text: "quantum teleportation"})
	if len(report.Candidates) != 0 || len(report.ConflictGroups) != 0 {
		t.Fatal("expected empty report for unrelated intent")
	}
}

func TestMatchIsDeterministic(t *testing.T) {
	reg := loadTestRegistry(t)
	intent := Intent{TaskID: "t6", Text: "weather forecast 天气"}
	first := Match(reg, intent)
	second := Match(reg, intent)

	if len(first.Candidates) != len(second.Candidates) {
		t.Fatal("candidate count differs across runs")
	}
	for i := range first.Candidates {
		if first.Candidates[i].Tool.ID != second.Candidates[i].Tool.ID {
			t.Fatalf("ordering differs at %d: %s vs %s", i,
				first.Candidates[i].Tool.ID, second.Candidates[i].Tool.ID)
		}
	}
}

func TestTokenize(t *testing.T) {
	tokens := tokenize("Weather, 天气/forecast  RAIN!")
	want := map[string]bool{"weather": true, "天气": true, "forecast": true, "rain": true}
	if len(tokens) != len(want) {
		t.Fatalf("unexpected tokens: %v", tokens)
	}
	for _, token := range tokens {
		if !want[token] {
			t.Fatalf("unexpected token %q", token)
		}
	}
}
