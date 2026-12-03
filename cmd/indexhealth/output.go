package main

import (
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/lsafjasf/20261204/indexhealth/internal/model"
	"github.com/lsafjasf/20261204/indexhealth/internal/service"
)

func printCheckReport(w io.Writer, r *model.HealthReport) {
	status := "HEALTHY"
	if !r.OverallOK {
		status = "UNHEALTHY"
	}
	fmt.Fprintf(w, "== 索引健康检查 ==\n")
	fmt.Fprintf(w, "工作区: %s\n", r.Root)
	fmt.Fprintf(w, "结论: %s ｜ 待修复差异: %d ｜ mock: %s (%s)\n\n", status, r.Summary.Open, r.MockStatus, r.MockURL)

	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "检查项\t结果\t期望\t实际")
	for _, c := range r.Checks {
		mark := "OK"
		if !c.OK {
			mark = "DIFF"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", c.Title, mark, c.Expected, c.Actual)
	}
	tw.Flush()

	if r.Gate != nil {
		fmt.Fprintf(w, "\n-- 切换闸门 --\n")
		printGate(w, r.Gate)
	}

	if len(r.Diffs) > 0 {
		fmt.Fprintf(w, "\n-- 差异明细 --\n")
		for _, d := range r.Diffs {
			fmt.Fprintf(w, "[%s] %s %s\n", d.ID, d.Category, d.Scope)
			fmt.Fprintf(w, "    期望: %s\n", d.Expected)
			fmt.Fprintf(w, "    实际: %s\n", d.Actual)
			fmt.Fprintf(w, "    %s\n", d.Message)
			fmt.Fprintf(w, "    修复动作: %s  (indexhealth repair --diff %s)\n", d.FixAction, d.ID)
		}
	}
}

func printGate(w io.Writer, g *model.GateResult) {
	fmt.Fprintf(w, "闸门结论: %s ｜ mock 全部 equal: %v\n", map[bool]string{true: "PASS", false: "FAIL"}[g.OK], g.MockOK)
	for _, item := range g.Items {
		mark := "PASS"
		if !item.OK {
			mark = "FAIL"
		}
		fmt.Fprintf(w, "[%s] %s (%s): 期望 %s / 实际 %s — %s\n", mark, item.Title, item.Name, item.Expected, item.Actual, item.Message)
	}
}

func printPlan(w io.Writer, p *model.RebuildPlan) {
	fmt.Fprintf(w, "== 重建计划 %s ==\n", p.PlanID)
	fmt.Fprintf(w, "%s\n", p.Reason)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "序号\t步骤\t动作\t关联差异\t状态")
	for _, s := range p.Steps {
		ids := ""
		for i, id := range s.DiffIDs {
			if i > 0 {
				ids += ","
			}
			ids += id
		}
		fmt.Fprintf(tw, "%d\t%s %s\t%s\t%s\t%s\n", s.Seq, s.ID, s.Title, s.Action, ids, s.Status)
	}
	tw.Flush()
	fmt.Fprintf(w, "\n计划已写入 rebuild-plan.json；逐项修复示例: indexhealth repair --diff D-001\n")
}

func printRepairOutcome(w io.Writer, o *service.RepairOutcome) {
	fmt.Fprintf(w, "差异 %s（%s）: %s\n", o.DiffID, o.Action, o.Note)
	if o.Resolved {
		fmt.Fprintln(w, "复核结果: 差异已消除，differences.json 已更新为 fixed。")
	} else {
		fmt.Fprintln(w, "复核结果: 差异仍存在，请运行 check 查看最新状态。")
	}
}
