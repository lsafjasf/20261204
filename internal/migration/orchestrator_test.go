package migration

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lsafjasf/20261204/contractgate/internal/report"
)

func testConfig(t *testing.T) Config {
	t.Helper()
	tmp := t.TempDir()
	return Config{
		Root:         "../..",
		OutDir:       filepath.Join(tmp, "report"),
		ArtifactsDir: filepath.Join(tmp, "artifacts"),
	}
}

func TestRunDemoProducesReportsPageAndRollback(t *testing.T) {
	cfg := testConfig(t)
	out, err := RunDemo(cfg)
	if err != nil {
		t.Fatalf("RunDemo: %v", err)
	}

	mustExist := []string{
		out.Paths.ReportJSON, out.Paths.ReportMarkdown, out.Paths.VersionsJSON,
		out.Paths.ArtifactsJSON, out.Paths.PageHTML, out.Paths.StateJSON,
		out.Paths.RollbackState, out.Paths.DemoResult,
	}
	for _, p := range mustExist {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("expected artifact %s: %v", p, err)
		}
	}

	page, err := os.ReadFile(out.Paths.PageHTML)
	if err != nil {
		t.Fatal(err)
	}
	html := string(page)
	for _, want := range []string{
		"兼容性失败字段", "字段映射报告", "必填项变更", "枚举变更",
		"迁移失败回滚记录", "运行中请求绑定原契约", "prm-triage-legacy",
		"ticket_id", "P0",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("migration page missing content %q", want)
		}
	}
	if strings.Contains(html, "{{") {
		t.Error("page contains unrendered template actions")
	}

	versionsRaw, err := os.ReadFile(out.Paths.ArtifactsJSON)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(versionsRaw), `"prompts"`) || !strings.Contains(string(versionsRaw), `"parsers"`) {
		t.Error("artifacts/compat-versions.json should list prompts and parsers")
	}

	if out.Success.View.Status != "succeeded" || out.Success.View.ActiveContract != "2.0.0" {
		t.Fatalf("success view wrong: %+v", out.Success.View)
	}
	if len(out.Success.Flight.InFlightBoundV1) != 3 || len(out.Success.Flight.NewRequestsBoundV2) != 2 {
		t.Fatalf("expected 3 in-flight v1 and 2 new v2 flights, got %+v", out.Success.Flight)
	}
	if !out.Success.Flight.AllInFlightStillValid {
		t.Error("in-flight v1 requests must stay valid across cutover")
	}

	rb := out.Rollback.View
	if rb.Status != "rolled_back" || rb.ActiveContract != "1.0.0" {
		t.Fatalf("rollback view wrong: status=%s active=%s", rb.Status, rb.ActiveContract)
	}
	if rb.Rollback == nil || !rb.Rollback.Occurred || rb.Rollback.RestoredActive != "1.0.0" {
		t.Fatalf("rollback record wrong: %+v", rb.Rollback)
	}
	if !strings.Contains(rb.Rollback.Reason, "canary") {
		t.Errorf("rollback reason should explain injected failure: %s", rb.Rollback.Reason)
	}

	var state report.MigrationView
	raw, err := os.ReadFile(out.Paths.StateJSON)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	if state.Status != "succeeded" {
		t.Fatalf("persisted success state status=%s", state.Status)
	}
}

func TestRunMigrateRollbackScenario(t *testing.T) {
	cfg := testConfig(t)
	cfg.Scenario = "rollback"
	out, err := RunMigrate(cfg)
	if err != nil {
		t.Fatalf("RunMigrate: %v", err)
	}
	if out.View.Status != "rolled_back" || out.View.Rollback == nil {
		t.Fatalf("rollback scenario should persist rolled-back view: %+v", out.View)
	}
	if _, err := os.Stat(out.Paths.PageHTML); err != nil {
		t.Fatalf("page not written: %v", err)
	}
}
