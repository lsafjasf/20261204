// Package migration orchestrates the pre-release pipeline: compatibility
// scan, report generation, contract cutover with pinned in-flight requests,
// post-cutover verification and pointer-switch rollback.
package migration

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/lsafjasf/20261204/contractgate/internal/compat"
	"github.com/lsafjasf/20261204/contractgate/internal/contract"
	"github.com/lsafjasf/20261204/contractgate/internal/gateway"
	"github.com/lsafjasf/20261204/contractgate/internal/mapping"
	"github.com/lsafjasf/20261204/contractgate/internal/mockdata"
	"github.com/lsafjasf/20261204/contractgate/internal/report"
)

// InjectVerifyReason is the deterministic failure injected by rollback drills.
const InjectVerifyReason = "注入的迁移后校验失败：canary 探针 2/2 未通过（模拟 v2 发布后健康检查异常）"

// Inputs bundles everything the orchestrator needs.
type Inputs struct {
	Root    string
	V1      *contract.Contract
	V2      *contract.Contract
	Mapping *contract.MappingFile
	Bundle  *mockdata.Bundle
	Report  *compat.Report
}

// LoadInputs loads contracts, mapping, mock bundle and runs the compatibility scan.
func LoadInputs(root string) (*Inputs, error) {
	v1Path, v2Path, mapPath := contract.DefaultPaths(root)
	v1, err := contract.LoadContract(v1Path)
	if err != nil {
		return nil, err
	}
	v2, err := contract.LoadContract(v2Path)
	if err != nil {
		return nil, err
	}
	mf, err := contract.LoadMapping(mapPath)
	if err != nil {
		return nil, err
	}
	bundle, err := mockdata.Load(root)
	if err != nil {
		return nil, err
	}
	rep := compat.RunWith(bundle, v1, v2, mf, root)
	return &Inputs{Root: root, V1: v1, V2: v2, Mapping: mf, Bundle: bundle, Report: rep}, nil
}

// ScenarioConfig selects success or injected-failure rollback execution.
type ScenarioConfig struct {
	Name                string // success | rollback-drill
	InjectVerifyFailure bool
}

// ScenarioOutcome is one executed migration scenario.
type ScenarioOutcome struct {
	View     *report.MigrationView
	Registry *gateway.Registry
	Flight   *gateway.FlightDemoResult
}

// ExecuteScenario runs cutover + flight binding + verify, rolling back on failure.
func ExecuteScenario(in *Inputs, cfg ScenarioConfig) *ScenarioOutcome {
	view := &report.MigrationView{Scenario: cfg.Name, Status: "running", StartedAt: time.Now().UTC()}
	var steps []report.RunStep
	seq := 0
	add := func(phase, msg string, ok bool, detail string) {
		seq++
		steps = append(steps, report.RunStep{
			Seq: seq, At: time.Now().UTC().Format("15:04:05.000"),
			Phase: phase, Message: msg, OK: ok, Detail: detail,
		})
	}

	sum := in.Report.Summary
	add("detect", fmt.Sprintf("发布前兼容性检测完成：%d 个旧角色（提示词 %d / 调用方 %d / 解析器 %d），%d 条失败字段记录，%d 个对象必须升级",
		sum.ActorsTotal, sum.Prompts, sum.Callers, sum.Parsers, sum.FindingsTotal, sum.MustUpgrade),
		true, "Schema 差异与失败字段由本地 mock + Go 1.24 encoding/json 产出；报告已生成")
	add("report", "字段映射 / 必填项 / 枚举变更报告与兼容版本 JSON 已落盘", true, "report/compat-report.json, report/compat-report.md, artifacts/compat-versions.json")

	reg := gateway.NewRegistry(in.V1, in.V2)
	add("registry", "契约注册表初始化：v1 "+gateway.V1+" 为 active；v2 "+gateway.V2+" 已注册待发布", true, "注册表持有不可变契约快照，飞行请求在入口绑定版本")

	flightInput := BuildFlightInput(in)
	flight := gateway.RunFlightDemo(reg, flightInput)
	view.FlightEvents = convertEvents(flight.Events)
	add("cutover", fmt.Sprintf("切流完成：active=%s；%d 个在途 v1 请求绑定原契约并完成，%d 个切流后新请求绑定 v2",
		reg.Active(), len(flight.InFlightBoundV1), len(flight.NewRequestsBoundV2)),
		flight.AllInFlightStillValid, "运行中的请求不随 active 指针切换而改变契约")

	verifyOK, verifyDetail := verifyPostCutover(reg, flightInput)
	if cfg.InjectVerifyFailure || !verifyOK {
		reason := InjectVerifyReason
		if !cfg.InjectVerifyFailure && !verifyOK {
			reason = "迁移后冒烟校验失败：" + verifyDetail
		}
		add("verify", "迁移后校验失败，触发回滚流程", false, reason+"；"+verifyDetail)
		if err := reg.SetActive(gateway.V1); err != nil {
			add("rollback", "回滚 active 指针失败："+err.Error(), false, "")
		} else {
			add("rollback", fmt.Sprintf("迁移失败已回滚：active 指针恢复为 %s；在途请求继续按入口绑定的原契约执行，无中断", reg.Active()),
				true, "回滚策略=契约指针切换（contract-pointer-switch），无需重建连接")
		}
		rb := &report.RollbackView{
			Occurred: true, Scenario: cfg.Name, Reason: reason, At: time.Now().UTC(),
			RestoredActive: reg.Active(), Steps: append([]report.RunStep(nil), steps...),
		}
		view.Rollback = rb
		view.Status = "rolled_back"
		view.ActiveContract = reg.Active()
		view.FinishedAt = time.Now().UTC()
		view.Steps = steps
		view.FlightSummary = fmt.Sprintf("回滚演练中 %d 个在途 v1 请求与 %d 个 v2 新请求均按各自绑定契约完成",
			len(flight.InFlightBoundV1), len(flight.NewRequestsBoundV2))
		return &ScenarioOutcome{View: view, Registry: reg, Flight: flight}
	}

	add("verify", "迁移后冒烟校验通过：v2 原生样例与映射适配器样例全部满足 v2 契约，stdlib strict decode 成功", true, verifyDetail)
	view.Status = "succeeded"
	view.ActiveContract = reg.Active()
	view.FinishedAt = time.Now().UTC()
	view.Steps = steps
	view.FlightSummary = fmt.Sprintf("%d 个运行中请求绑定原契约 v1 完成；%d 个切流后新请求绑定 v2",
		len(flight.InFlightBoundV1), len(flight.NewRequestsBoundV2))
	return &ScenarioOutcome{View: view, Registry: reg, Flight: flight}
}

// BuildFlightInput picks representative mock documents for the binding demo.
func BuildFlightInput(in *Inputs) gateway.FlightDemoInput {
	sample := func(id string) json.RawMessage {
		for _, a := range in.Bundle.All() {
			if a.ID == id {
				return a.Sample
			}
		}
		return nil
	}
	adapted, err := mapping.Apply(sample("prm-triage-en"), in.Mapping)
	var adaptedRaw json.RawMessage
	if err == nil {
		adaptedRaw = adapted.MustJSON()
	}
	return gateway.FlightDemoInput{
		InFlightV1: []gateway.FlightSample{
			{ID: "FLT-V1-001", Label: "旧提示词 prm-triage-en 的产出", Raw: sample("prm-triage-en")},
			{ID: "FLT-V1-002", Label: "调用方 caller-support-portal 抓包", Raw: sample("caller-support-portal")},
			{ID: "FLT-V1-003", Label: "解析器 parser-go-triage 的输入", Raw: sample("parser-go-triage")},
		},
		NewV2: []gateway.FlightSample{
			{ID: "FLT-V2-001", Label: "调用方 caller-analytics-v2 原生 v2", Raw: sample("caller-analytics-v2")},
			{ID: "FLT-V2-002", Label: "旧提示词 prm-triage-en 经映射适配器", Raw: adaptedRaw},
		},
	}
}

func verifyPostCutover(reg *gateway.Registry, in gateway.FlightDemoInput) (bool, string) {
	v2Contract, err := reg.Binding(gateway.V2)
	if err != nil {
		return false, err.Error()
	}
	checked := 0
	for _, s := range in.NewV2 {
		if len(s.Raw) == 0 {
			return false, "missing sample " + s.ID
		}
		failures, err := contract.ValidateDocument(s.Raw, v2Contract)
		if err != nil || len(failures) > 0 {
			return false, fmt.Sprintf("%s: %d failures (%v)", s.ID, len(failures), firstFailure(failures))
		}
		checked++
	}
	return true, fmt.Sprintf("%d/%d v2 冒烟样例通过 schema 校验", checked, len(in.NewV2))
}

func firstFailure(fs []contract.Failure) string {
	if len(fs) == 0 {
		return ""
	}
	return fs[0].FieldPath + ":" + fs[0].Code
}

func convertEvents(events []gateway.TraceEvent) []report.RunStep {
	out := make([]report.RunStep, 0, len(events))
	for _, e := range events {
		out = append(out, report.RunStep{
			Seq: e.Seq, At: e.At, Phase: e.Phase, Message: e.Message, OK: e.OK, Detail: e.Detail,
			FlightID: e.FlightID, BoundVersion: e.BoundVersion, ActiveVersion: e.ActiveVersion,
		})
	}
	return out
}
