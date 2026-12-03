package app

import (
	"fmt"
	"io"
	"strings"

	"contextbudget/internal/planner"
)

const (
	ruleLine = "════════════════════════════════════════════════════════════════════════"
	sepLine  = "────────────────────────────────────────────────────────────────────────"
)

// WriteSummary prints the Chinese text budget summary to w. The layout mirrors
// the auditable CLI output: rules, budget metrics, three-layer ledger, step /
// mock counts, and either the local-mock dispatch or the over-limit sources.
func WriteSummary(w io.Writer, outcome *planner.Outcome) {
	r := outcome.Report
	b := r.Budget
	snap := r.Compression

	fmt.Fprintln(w, ruleLine)
	fmt.Fprintf(w, "上下文预算闸门 · 请求 %s · %s\n", r.RequestID, r.Title)
	if r.Status == planner.StatusReady {
		fmt.Fprintln(w, "状态: 就绪（预算满足，可继续请求）")
	} else if r.StopCode == planner.StopCodeHardFloor {
		fmt.Fprintln(w, "状态: 已停止（硬约束/预算无法满足，未生成）")
	} else {
		fmt.Fprintln(w, "状态: 已停止（压缩后仍超过预算，未生成）")
	}
	if r.StopCode != "" {
		fmt.Fprintf(w, "停止码: %s\n", r.StopCode)
	}
	fmt.Fprintln(w, sepLine)

	writeMetric(w, "模型窗口", b.ContextWindow, "tokens")
	writeMetric(w, "输出预留", b.ReserveOutputTokens, "tokens")
	writeMetric(w, "安全余量", b.SafetyMarginTokens, "tokens")
	writeMetric(w, "请求开销", b.RequestOverheadTokens, "tokens")
	fmt.Fprintf(w, "%s%d tokens (窗口-输出预留-安全余量)\n", "输入预算"+strings.Repeat(" ", 15), b.InputAllowanceTokens)
	fmt.Fprintf(w, "Token 重估: 压缩前 %d → 压缩后 %d（节省 %d）\n",
		b.BeforeTotalTokens, b.AfterTotalTokens, b.SavedTokens)
	remainingSuffix := "tokens（负数表示超限）"
	fmt.Fprintf(w, "%s%d %s\n", "预算剩余"+strings.Repeat(" ", 15), b.RemainingTokens, remainingSuffix)

	fmt.Fprintln(w, sepLine)
	fmt.Fprintln(w, "分层压缩（压缩前 → 压缩后 / 节省）:")
	for _, layer := range snap.Layers {
		writeLayerLine(w, layer)
	}
	fmt.Fprintf(w, "压缩动作 %d 步；本地 mock 响应 %d 条；压缩轮次 %d\n",
		len(snap.Steps), len(snap.MockCalls), snap.Rounds)

	fmt.Fprintln(w, sepLine)
	if r.Dispatch != nil {
		d := r.Dispatch
		fmt.Fprintf(w, "闸门通过后已由本地 mock 发起生成: %s（%d tokens）\n", d.MockResponseID, d.CompletionTokens)
		fmt.Fprintf(w, "回复预览: %s\n", d.CompletionPreview)
	} else if r.OverlimitSource != nil {
		ol := r.OverlimitSource
		fmt.Fprintln(w, "超限来源（必须停止，禁止静默截断）:")
		fmt.Fprintln(w, ol.Message)
		fmt.Fprintf(w, "预算算术: 输入预算 %d tokens；不可压缩/剩余需求 %d tokens；缺口 %d tokens\n",
			ol.InputAllowanceTokens, ol.RequiredInputTokens, ol.DeficitTokens)
		for i, src := range ol.Sources {
			fmt.Fprintf(w, "  %d. [%s/%s] %s  %d tokens（%.1f%%）\n",
				i+1, src.LayerLabel, src.Kind, src.ItemID, src.Tokens, src.SharePct)
			fmt.Fprintf(w, "     sha256:%s\n", src.SHA256[:16])
			fmt.Fprintf(w, "     预览: %s\n", src.Preview)
		}
		fmt.Fprintf(w, "最大超限来源: %s（%d tokens）\n", ol.LargestSource.ItemID, ol.LargestSource.Tokens)
	}

	fmt.Fprintln(w, sepLine)
	fmt.Fprintf(w, "JSON 写回: %s（compression_snapshot / overlimit_source）\n", r.Artifacts.WritebackJSON)
	fmt.Fprintf(w, "报告 JSON: %s\n", r.Artifacts.ReportJSON)
	fmt.Fprintf(w, "预算页:    %s\n", r.Artifacts.BudgetPage)
	fmt.Fprintln(w, ruleLine)
}

func writeMetric(w io.Writer, label string, value int, unit string) {
	fmt.Fprintf(w, "%s%s%d %s\n", label, strings.Repeat(" ", 15), value, unit)
}

func writeLayerLine(w io.Writer, layer planner.LayerSnapshot) {
	fmt.Fprintf(w, "  %-4s%s%4d → %5d（-%d）\n",
		layer.Label, strings.Repeat(" ", 10), layer.BeforeTokens, layer.AfterTokens, layer.SavedTokens)
}
