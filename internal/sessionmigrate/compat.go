package sessionmigrate

import (
	"fmt"
	"strings"
)

// CompatJudge decides whether a finding is safe for old clients. The real
// deployment could back this interface with a remote model; the demo and
// tests use MockCompatJudge, a fully deterministic local rule engine.
type CompatJudge interface {
	Judge(f Finding) Verdict
	Name() string
}

// MockCompatJudge is the local mock replacing the remote compatibility model.
type MockCompatJudge struct{}

// NewMockCompatJudge constructs the deterministic judge.
func NewMockCompatJudge() *MockCompatJudge { return &MockCompatJudge{} }

func (j *MockCompatJudge) Name() string { return JudgeName }

const (
	reasonDefault = "mock 默认策略：未登记的附加结构不投影到旧客户端视图，会话核心四要素不受影响。"
	reasonU01     = "v2 session 元数据对象可展开回 v1 顶层 session_id/title/时间字段。"
	reasonC01     = "顶层实验开关字段不属于会话状态，迁移时丢弃并留痕。"
	reasonC02     = "消息上的链路追踪扩展键，旧客户端不消费，丢弃不影响消息内容与分支归属。"
	reasonC03     = "未知消息角色无法映射到 v1 role 枚举，旧客户端渲染会失败，必须中止迁移并回退。"
	reasonC04     = "分支图提示为附加元数据，保留到 v2 legacy_extensions，图拓扑本身不受影响。"
	reasonC05     = "来源不明的遗留大对象，无法确认语义，按 mock 策略剥离。"
)

// Judge applies the deterministic rule table. Rule ids mirror the acceptance
// cases C01-C05 (input unknowns), U01 (session mapping) and DEFAULT.
func (j *MockCompatJudge) Judge(f Finding) Verdict {
	v := Verdict{
		FindingPath:    f.Path,
		Source:         f.Source,
		Kind:           f.Kind,
		Actual:         f.Actual,
		Judge:          JudgeName,
		LegacyReadable: true,
	}

	if f.Source == SourceUpgrade {
		if f.Path == "session" {
			v.Decision = DecisionMap
			v.CaseID = "U01"
			v.Reason = reasonU01
			return v
		}
		v.Decision = DecisionDropLegacy
		v.CaseID = "DEFAULT"
		v.Reason = reasonDefault
		return v
	}

	switch {
	case f.Kind == KindUnknownEnum && f.Field == "role":
		v.Decision = DecisionBlock
		v.LegacyReadable = false
		v.CaseID = "C03"
		v.Reason = reasonC03
	case f.Field == "graph_hint":
		v.Decision = DecisionPreserve
		v.CaseID = "C04"
		v.Reason = reasonC04
	case f.Path == "client_experiments" || f.Field == "client_experiments":
		v.Decision = DecisionDrop
		v.CaseID = "C01"
		v.Reason = reasonC01
	case strings.HasPrefix(f.Path, "messages[") && f.Field == "x_trace_id":
		v.Decision = DecisionDrop
		v.CaseID = "C02"
		v.Reason = reasonC02
	case f.Path == "legacy_blob" || f.Field == "legacy_blob":
		v.Decision = DecisionDrop
		v.CaseID = "C05"
		v.Reason = reasonC05
	default:
		v.Decision = DecisionDrop
		v.CaseID = "C05"
		v.Reason = reasonC05
	}
	return v
}

// upgradeFindings returns the fixed v1 -> v2 structural delta findings. The
// branch merge relation is only present when the graph actually has a merge.
func upgradeFindings(hasMerge bool) []Finding {
	findings := []Finding{
		{Source: SourceUpgrade, Path: "session", Field: "session", Kind: KindNewStructure},
		{Source: SourceUpgrade, Path: "messages[*].position", Field: "position", Kind: KindRenamed},
		{Source: SourceUpgrade, Path: "summaries[*].scope", Field: "scope", Kind: KindNewStructure},
		{Source: SourceUpgrade, Path: "tool_plans[*].scope", Field: "scope", Kind: KindNewStructure},
		{Source: SourceUpgrade, Path: "tool_plans[*].status", Field: "status", Kind: KindRenamed},
		{Source: SourceUpgrade, Path: "tool_plans[*].input", Field: "input", Kind: KindRenamed},
		{Source: SourceUpgrade, Path: "branches[*].parent", Field: "parent", Kind: KindNewRelation},
	}
	if hasMerge {
		findings = append(findings, Finding{
			Source: SourceUpgrade, Path: "branches[*].merge", Field: "merge", Kind: KindNewRelation,
		})
	}
	findings = append(findings, Finding{
		Source: SourceUpgrade, Path: "tool_plans[*].resume", Field: "resume", Kind: KindNewStructure,
	})
	return findings
}

// Analyze merges input and upgrade findings, judges all of them and builds
// the aggregate compatibility summary.
func (j *MockCompatJudge) Analyze(inputFindings []Finding, hasMerge bool) ([]Finding, []Verdict, *CompatSummary) {
	upgrades := upgradeFindings(hasMerge)
	all := make([]Finding, 0, len(inputFindings)+len(upgrades))
	all = append(all, inputFindings...)
	all = append(all, upgrades...)

	verdicts := make([]Verdict, 0, len(all))
	summary := &CompatSummary{
		Total:      len(all),
		BySource:   map[string]int{},
		ByDecision: map[string]int{},
		Judge:      j.Name(),
	}
	blocked := false
	for _, f := range all {
		v := j.Judge(f)
		verdicts = append(verdicts, v)
		summary.BySource[f.Source]++
		summary.ByDecision[v.Decision]++
		if v.Decision == DecisionBlock {
			blocked = true
		}
	}
	summary.Blocked = blocked
	summary.LegacyCompatible = !blocked
	return all, verdicts, summary
}

// BlockReason renders the failure reason for the first blocking verdict.
func BlockReason(v Verdict) string {
	return fmt.Sprintf("mock compatibility judge blocked %s (%s): %s", v.FindingPath, v.CaseID, v.Reason)
}
