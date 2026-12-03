package report

import (
	"fmt"
	"strings"

	"github.com/lsafjasf/20261204/contractgate/internal/compat"
)

// RenderMarkdown builds the human-readable pre-release report.
func RenderMarkdown(r *compat.Report) []byte {
	var b strings.Builder
	b.WriteString("# 结构化输出契约发布前兼容性报告\n\n")
	fmt.Fprintf(&b, "- 生成时间(UTC): %s\n", r.GeneratedAt.Format("2006-01-02 15:04:05"))
	fmt.Fprintf(&b, "- 工具链: %s\n", r.Toolchain)
	fmt.Fprintf(&b, "- 兼容性执行: %s\n", r.StandardLib)
	fmt.Fprintf(&b, "- 契约变更: `%s` → `%s`\n\n", r.OldContract, r.NewContract)

	s := r.Summary
	b.WriteString("## 1. 结论摘要\n\n")
	fmt.Fprintf(&b, "| 指标 | 数量 |\n|---|---|\n")
	fmt.Fprintf(&b, "| 检测对象总数（提示词/调用方/解析器） | %d（%d / %d / %d） |\n", s.ActorsTotal, s.Prompts, s.Callers, s.Parsers)
	fmt.Fprintf(&b, "| 原生兼容 v2 | %d |\n", s.NativeCompatible)
	fmt.Fprintf(&b, "| 经字段映射适配器可兼容 | %d |\n", s.MapViaAdapter)
	fmt.Fprintf(&b, "| 必须升级（仍有失败字段） | %d |\n", s.MustUpgrade)
	fmt.Fprintf(&b, "| 兼容性失败字段（legacy vs v2） | %d 条 / %d 个不同字段 |\n\n", s.FindingsTotal, s.FailureFields)

	b.WriteString("## 2. 字段映射报告（v1 → v2）\n\n")
	b.WriteString("| # | v1 字段 | v2 字段 | 转换 | 破坏性 | 说明 |\n|---|---|---|---|---|---|\n")
	for i, e := range r.Mapping.Entries {
		breaking := "否"
		if e.Breaking {
			breaking = "是"
		}
		fmt.Fprintf(&b, "| %d | `%s` | `%s` | %s | %s | %s |\n", i+1, e.From, e.To, e.Transform, breaking, mdEscape(e.Note))
	}
	b.WriteString("\n")

	b.WriteString("## 3. 必填项变更\n\n")
	b.WriteString("| 字段坐标 | v1 必填 | v2 必填 | 变更 | 映射目标 |\n|---|---|---|---|---|\n")
	for _, rc := range r.Diff.RequiredChanges {
		mapped := "—"
		if rc.MappedTo != "" {
			mapped = "`" + rc.MappedTo + "`"
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s | %s |\n", rc.Field, yesNo(rc.V1Required), yesNo(rc.V2Required), rc.Change, mapped)
	}
	b.WriteString("\n")

	b.WriteString("## 4. 枚举变更\n\n")
	for _, ec := range r.Diff.EnumChanges {
		fmt.Fprintf(&b, "### `%s`\n\n", ec.FieldPath)
		fmt.Fprintf(&b, "- v1 枚举: `%s`\n", strings.Join(ec.From, ", "))
		fmt.Fprintf(&b, "- v2 枚举: `%s`\n", strings.Join(ec.To, ", "))
		if len(ec.Added) > 0 {
			fmt.Fprintf(&b, "- 新增: `%s`\n", strings.Join(ec.Added, ", "))
		}
		if len(ec.Removed) > 0 {
			fmt.Fprintf(&b, "- 移除: `%s`\n", strings.Join(ec.Removed, ", "))
		}
		if len(ec.Renamed) > 0 {
			pairs := make([]string, 0, len(ec.Renamed))
			for _, rn := range ec.Renamed {
				pairs = append(pairs, fmt.Sprintf("`%s`→`%s`", rn.From, rn.To))
			}
			fmt.Fprintf(&b, "- 更名映射: %s\n", strings.Join(pairs, ", "))
		}
		b.WriteString("\n")
	}

	b.WriteString("## 5. 各角色兼容性结论\n\n")
	b.WriteString("| 类型 | ID | 名称 | 版本 | 目标契约 | 结论 | 原始失败字段数 |\n|---|---|---|---|---|---|---|\n")
	for _, a := range r.Actors {
		fmt.Fprintf(&b, "| %s | `%s` | %s | %s | `%s` | **%s** | %d |\n",
			kindCN(a.Kind), a.ID, mdEscape(a.Name), a.Version, a.TargetContract, decisionCN(a.Decision), a.FailureCount)
	}
	b.WriteString("\n")

	b.WriteString("## 6. 兼容性失败字段明细\n\n")
	b.WriteString("| 角色 | 版本 | 字段路径 | 错误码 | 严重度 | 实际值 | 期望 | 映射可解 | 说明 |\n|---|---|---|---|---|---|---|---|---|\n")
	for _, f := range r.Findings {
		if f.Stage != "legacy_vs_v2" {
			continue
		}
		fmt.Fprintf(&b, "| %s %s | %s | `%s` | `%s` | %s | `%s` | `%s` | %s | %s |\n",
			kindCN(f.ActorKind), f.ActorID, f.ActorVersion, f.FieldPath, f.Code, f.Severity,
			mdEscape(actualOrDash(f.Actual)), mdEscape(f.Expected), yesNo(f.ResolvedByMap), mdEscape(f.Message))
	}
	b.WriteString("\n## 7. 旧提示词 / 调用方 / 解析器版本清单\n\n")
	b.WriteString("版本清单已写入 `artifacts/compat-versions.json`（同时输出 `report/compat-versions.json`）。\n\n")
	b.WriteString("- 提示词: ")
	for i, p := range r.Versions.Prompts {
		if i > 0 {
			b.WriteString("；")
		}
		fmt.Fprintf(&b, "`%s@%s`", p.ID, p.Version)
	}
	b.WriteString("\n- 调用方: ")
	for i, c := range r.Versions.Callers {
		if i > 0 {
			b.WriteString("；")
		}
		fmt.Fprintf(&b, "`%s@%s`", c.ID, c.Version)
	}
	b.WriteString("\n- 解析器: ")
	for i, p := range r.Versions.Parsers {
		if i > 0 {
			b.WriteString("；")
		}
		fmt.Fprintf(&b, "`%s@%s`", p.ID, p.Version)
	}
	b.WriteString("\n")
	return []byte(b.String())
}

func kindCN(k string) string {
	switch k {
	case "prompt":
		return "提示词"
	case "caller":
		return "调用方"
	case "parser":
		return "解析器"
	default:
		return k
	}
}

func decisionCN(d string) string {
	switch d {
	case compat.DecisionNative:
		return "原生兼容"
	case compat.DecisionMapAdapter:
		return "映射后兼容"
	case compat.DecisionMustUpgrade:
		return "必须升级"
	default:
		return d
	}
}

func yesNo(b bool) string {
	if b {
		return "是"
	}
	return "否"
}

func actualOrDash(v any) string {
	if v == nil {
		return "—"
	}
	return fmt.Sprint(v)
}

func mdEscape(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}
