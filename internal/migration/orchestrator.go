package migration

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/lsafjasf/20261204/contractgate/internal/gateway"
	"github.com/lsafjasf/20261204/contractgate/internal/report"
)

// Config locates the workspace and output directories.
type Config struct {
	Root         string // workspace root (contains contracts/ and mock/)
	OutDir       string // generated reports, default <root>/report
	ArtifactsDir string // harness artifacts, default <root>/artifacts
	Scenario     string // success | rollback (migrate command)
}

// Paths collects the files produced by a run.
type Paths struct {
	ReportJSON     string `json:"report_json"`
	ReportMarkdown string `json:"report_markdown"`
	VersionsJSON   string `json:"versions_json"`
	ArtifactsJSON  string `json:"artifacts_versions_json"`
	PageHTML       string `json:"page_html"`
	StateJSON      string `json:"state_json,omitempty"`
	RollbackState  string `json:"rollback_state_json,omitempty"`
	DemoResult     string `json:"demo_result_json,omitempty"`
}

// Outcome is the result of a single `migrate` run.
type Outcome struct {
	Inputs *Inputs
	View   *report.MigrationView
	Paths  Paths
}

// DemoOutcome is the result of `demo` (check + success + rollback drill).
type DemoOutcome struct {
	Inputs   *Inputs
	Success  *ScenarioOutcome
	Rollback *ScenarioOutcome
	Paths    Paths
}

func (c Config) withDefaults() Config {
	if c.Root == "" {
		c.Root = "."
	}
	if c.OutDir == "" {
		c.OutDir = filepath.Join(c.Root, "report")
	}
	if c.ArtifactsDir == "" {
		c.ArtifactsDir = filepath.Join(c.Root, "artifacts")
	}
	return c
}

// WriteReportArtifacts writes JSON report, Markdown report and versions JSON
// to both report/ and artifacts/.
func WriteReportArtifacts(cfg Config, in *Inputs) (Paths, error) {
	cfg = cfg.withDefaults()
	p := Paths{
		ReportJSON:     filepath.Join(cfg.OutDir, report.ReportJSONPath),
		ReportMarkdown: filepath.Join(cfg.OutDir, report.MarkdownPath),
		VersionsJSON:   filepath.Join(cfg.OutDir, report.VersionsPath),
		ArtifactsJSON:  filepath.Join(cfg.ArtifactsDir, report.VersionsPath),
		PageHTML:       filepath.Join(cfg.OutDir, report.PagePath),
	}
	if err := report.WriteJSON(p.ReportJSON, in.Report); err != nil {
		return p, err
	}
	if err := report.WriteBytes(p.ReportMarkdown, report.RenderMarkdown(in.Report), 0o644); err != nil {
		return p, err
	}
	if err := report.WriteJSON(p.VersionsJSON, in.Report.Versions); err != nil {
		return p, err
	}
	if err := report.WriteJSON(p.ArtifactsJSON, in.Report.Versions); err != nil {
		return p, err
	}
	return p, nil
}

// RunCheck executes only the compatibility scan and renders the result page.
func RunCheck(cfg Config) (*Inputs, Paths, error) {
	cfg = cfg.withDefaults()
	in, err := LoadInputs(cfg.Root)
	if err != nil {
		return nil, Paths{}, err
	}
	paths, err := WriteReportArtifacts(cfg, in)
	if err != nil {
		return in, paths, err
	}
	data := report.PageData{
		Title: "契约兼容性检测页", GeneratedAt: in.Report.GeneratedAt,
		Toolchain: in.Report.Toolchain, ActiveNow: gateway.V1 + " (check only)",
		Report: in.Report,
	}
	if err := report.WritePage(paths.PageHTML, data); err != nil {
		return in, paths, err
	}
	return in, paths, nil
}

// RunMigrate runs one scenario and writes state + page.
func RunMigrate(cfg Config) (*Outcome, error) {
	cfg = cfg.withDefaults()
	in, err := LoadInputs(cfg.Root)
	if err != nil {
		return nil, err
	}
	paths, err := WriteReportArtifacts(cfg, in)
	if err != nil {
		return nil, err
	}
	scenario := cfg.Scenario
	if scenario != "" && scenario != "success" && scenario != "rollback" {
		return nil, fmt.Errorf("unknown scenario %q (want success|rollback)", scenario)
	}
	inject := scenario == "rollback"
	name := scenario
	if name == "" {
		name = "success"
	}
	out := ExecuteScenario(in, ScenarioConfig{Name: name, InjectVerifyFailure: inject})
	statePath := filepath.Join(cfg.OutDir, report.StatePath)
	out.View.StateFile = statePath
	if err := report.WriteJSON(statePath, out.View); err != nil {
		return nil, err
	}
	paths.StateJSON = statePath

	data := report.PageData{
		Title: "契约迁移页", GeneratedAt: time.Now().UTC(),
		Toolchain: in.Report.Toolchain, ActiveNow: out.View.ActiveContract,
		Report: in.Report,
	}
	if out.View.Status == "succeeded" {
		data.Success = out.View
	} else {
		data.Rollback = out.View
	}
	if err := report.WritePage(paths.PageHTML, data); err != nil {
		return nil, err
	}
	return &Outcome{Inputs: in, View: out.View, Paths: paths}, nil
}

// RunDemo runs the scan plus a successful release and a rollback drill, then
// writes the combined migration page and demo result.
func RunDemo(cfg Config) (*DemoOutcome, error) {
	cfg = cfg.withDefaults()
	in, err := LoadInputs(cfg.Root)
	if err != nil {
		return nil, err
	}
	paths, err := WriteReportArtifacts(cfg, in)
	if err != nil {
		return nil, err
	}
	success := ExecuteScenario(in, ScenarioConfig{Name: "success", InjectVerifyFailure: false})
	rollback := ExecuteScenario(in, ScenarioConfig{Name: "rollback-drill", InjectVerifyFailure: true})

	successState := filepath.Join(cfg.OutDir, report.StatePath)
	rollbackState := filepath.Join(cfg.OutDir, report.RollbackStatePath)
	success.View.StateFile = successState
	rollback.View.StateFile = rollbackState
	if err := report.WriteJSON(successState, success.View); err != nil {
		return nil, err
	}
	if err := report.WriteJSON(rollbackState, rollback.View); err != nil {
		return nil, err
	}
	paths.StateJSON = successState
	paths.RollbackState = rollbackState

	data := report.PageData{
		Title: "契约迁移页 · 发布结果与回滚演练", GeneratedAt: time.Now().UTC(),
		Toolchain: in.Report.Toolchain,
		ActiveNow: "v2.0.0（成功发布实例）；回滚演练实例已恢复 v1.0.0",
		Report:    in.Report,
		Success:   success.View,
		Rollback:  rollback.View,
	}
	if err := report.WritePage(paths.PageHTML, data); err != nil {
		return nil, err
	}
	demoResult := map[string]any{
		"generated_at": time.Now().UTC(),
		"report":       in.Report,
		"success":      success.View,
		"rollback":     rollback.View,
		"paths":        paths,
	}
	demoPath := filepath.Join(cfg.OutDir, report.DemoResultPath)
	if err := report.WriteJSON(demoPath, demoResult); err != nil {
		return nil, err
	}
	paths.DemoResult = demoPath
	return &DemoOutcome{Inputs: in, Success: success, Rollback: rollback, Paths: paths}, nil
}
