package report

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"contextbudget/internal/planner"
)

func sampleReport(status string) *planner.Report {
	return &planner.Report{
		RequestID: "test-001",
		Title:     "报告渲染测试",
		Status:    status,
		Message:   "测试消息",
		Model: planner.ModelConfig{
			ID: "mock-window", ContextWindow: 2048, ReserveOutputTokens: 512,
			SafetyMarginTokens: 128, RequestOverheadTok: 32,
		},
		Budget: planner.Budget{
			ContextWindow: 2048, ReserveOutputTokens: 512, SafetyMarginTokens: 128,
			RequestOverheadTokens: 32, InputAllowanceTokens: 1408,
			BeforeTotalTokens: 2360, AfterTotalTokens: 2338, SavedTokens: 22,
			RemainingTokens: -930, Fits: false, CompressionApplied: true,
		},
		Compression: &planner.Snapshot{
			RequestID: "test-001",
			Final:     planner.Ledger{LockedTokens: 1846, GoalTokens: 171, HistoryTokens: 289, OverheadTokens: 32, TotalTokens: 2338},
			Layers: []planner.LayerSnapshot{{
				Layer: "locked", Label: "锁定内容", BeforeTokens: 1868, AfterTokens: 1846, SavedTokens: 22,
				Items: []planner.Item{{ID: "HARD-01", Layer: "locked", Kind: "hard_constraint", Hard: true,
					BeforeTokens: 505, AfterTokens: 505, BeforeSHA256: strings.Repeat("a", 64), AfterSHA256: strings.Repeat("a", 64),
					BeforePreview: "【不可删除硬约束 HARD-01】预览", AfterPreview: "【不可删除硬约束 HARD-01】预览",
					Action: "mock_retain_verbatim", MockResponseID: "MOCK-CR-HARD-01"},
				},
			}},
			Steps:     []planner.Step{{Seq: 1, Round: 0, Layer: "locked", Action: "locked_constraint_mock_retain", TargetID: "HARD-01", Detail: "d", BeforeTokens: 505, AfterTokens: 505, EstimatedTotalAfter: 2360, MockResponseID: "MOCK-CR-HARD-01"}},
			MockCalls: []planner.MockCall{{Scope: "locked_constraint", TargetID: "HARD-01", MockResponseID: "MOCK-CR-HARD-01", Decision: "retain_verbatim", Source: "local-mock"}},
		},
		OverlimitSource: &planner.OverlimitSource{
			Code: planner.StopCodeHardFloor, Message: "硬约束无法满足", Stage: "hard_gate",
			InputAllowanceTokens: 1408, RequiredInputTokens: 1660, DeficitTokens: 252,
			Sources:       []planner.Source{{Layer: "locked", LayerLabel: "锁定内容", ItemID: "HARD-01", Kind: "hard_constraint", Tokens: 505, SharePct: 30.42, Hard: true, SHA256: strings.Repeat("b", 64), Preview: "来源预览"}},
			LargestSource: planner.Source{ItemID: "HARD-01", Tokens: 505},
		},
		Artifacts: planner.Artifacts{ReportJSON: "/tmp/budget-report.json", BudgetPage: "/tmp/budget.html"},
	}
}

func TestWriteAllRendersSelfContainedPageAndJSON(t *testing.T) {
	dir := t.TempDir()
	r := sampleReport(planner.StatusStopped)
	r.StopCode = planner.StopCodeHardFloor
	jsonPath, htmlPath, err := WriteAll(dir, r)
	if err != nil {
		t.Fatalf("WriteAll: %v", err)
	}
	if filepath.Base(jsonPath) != "budget-report.json" || filepath.Base(htmlPath) != "budget.html" {
		t.Fatalf("unexpected paths: %s %s", jsonPath, htmlPath)
	}
	page, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatal(err)
	}
	html := string(page)
	for _, want := range []string{"<!doctype html>", "超限停止面板", "HARD-01", "MOCK-CR-HARD-01",
		"aaaaaa", "✕ 已停止 · 硬约束/预算无法满足", "action-mock_retain_verbatim"} {
		if !strings.Contains(html, want) {
			t.Errorf("HTML missing %q", want)
		}
	}
	if strings.Contains(html, `<script`) || strings.Contains(html, "http://") || strings.Contains(html, "https://") {
		t.Error("page must be self-contained without scripts or external URLs")
	}
	reportJSON, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(reportJSON), "\"stop_code\": \"HARD_CONSTRAINT_FLOOR_EXCEEDED\"") {
		t.Error("report JSON missing stop_code with expected field order/format")
	}
	if strings.Contains(string(reportJSON), `\u003c`) {
		t.Error("report JSON should not HTML-escape Chinese-readable content")
	}
}

func TestReadyBadge(t *testing.T) {
	dir := t.TempDir()
	r := sampleReport(planner.StatusReady)
	r.OverlimitSource = nil
	r.Dispatch = &planner.Dispatch{Dispatched: true, Via: "local-mock", MockResponseID: "MOCK-COMP-X", CompletionTokens: 46, CompletionPreview: "ok"}
	if _, _, err := WriteAll(dir, r); err != nil {
		t.Fatal(err)
	}
	page, _ := os.ReadFile(filepath.Join(dir, "budget.html"))
	if !strings.Contains(string(page), "✓ 预算满足 · 放行请求") {
		t.Error("ready badge missing")
	}
}
