package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repoPath(parts ...string) string {
	return filepath.Join(append([]string{"..", ".."}, parts...)...)
}

func copyFixtureToTemp(t *testing.T, fixture string) string {
	t.Helper()
	raw, err := os.ReadFile(repoPath("testdata", fixture))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	path := filepath.Join(t.TempDir(), fixture)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatalf("copy fixture: %v", err)
	}
	return path
}

func TestRunFitScenarioWritesBackAndRenders(t *testing.T) {
	input := copyFixtureToTemp(t, "context-fit.input.json")
	reportDir := filepath.Join(t.TempDir(), "fit-report")
	var stdout, stderr bytes.Buffer
	code := Run(input, repoPath("mock", "constraint_responses.json"), reportDir, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run exit code = %d, stderr: %s", code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{"上下文预算闸门", "ctx-fit-002", "状态: 就绪", "1817", "2176",
		"MOCK-COMP-FIT-002", "JSON 写回:", "budget.html"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout missing %q", want)
		}
	}

	raw, err := os.ReadFile(input)
	if err != nil {
		t.Fatalf("read writeback: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("writeback is not JSON: %v", err)
	}
	if doc["budget_status"] != "ready" {
		t.Errorf("budget_status = %v", doc["budget_status"])
	}
	if doc["compression_snapshot"] == nil {
		t.Error("compression_snapshot missing from writeback")
	}
	if value, present := doc["overlimit_source"]; !present || value != nil {
		t.Errorf("fit writeback should carry explicit null overlimit_source, present=%v value=%v", present, value)
	}

	reportJSON, err := os.ReadFile(filepath.Join(reportDir, "budget-report.json"))
	if err != nil {
		t.Fatalf("read report json: %v", err)
	}
	if !bytes.Contains(reportJSON, []byte("\"status\": \"ready\"")) {
		t.Error("report json missing ready status")
	}
	page, err := os.ReadFile(filepath.Join(reportDir, "budget.html"))
	if err != nil {
		t.Fatalf("read budget page: %v", err)
	}
	html := string(page)
	for _, want := range []string{"上下文分层压缩预算页", "ctx-fit-002", "预算卡片", "压缩步骤与 Token 重估",
		"预算占用（按窗口比例）", "三层压缩明细", "本地 mock 响应登记", "MOCK-CR-HC-001", "✓ 预算满足 · 放行请求"} {
		if !strings.Contains(html, want) {
			t.Errorf("budget.html missing %q", want)
		}
	}
	for _, forbidden := range []string{"https://", "http://", `<script src`, "cdn."} {
		if strings.Contains(html, forbidden) {
			t.Errorf("budget.html must be self-contained and offline, found %q", forbidden)
		}
	}
}

func TestRunHardOverflowStopsWithCode2AndWritesSources(t *testing.T) {
	input := copyFixtureToTemp(t, "context-hard-overflow.input.json")
	reportDir := filepath.Join(t.TempDir(), "hard-report")
	var stdout, stderr bytes.Buffer
	code := Run(input, repoPath("mock", "constraint_responses.json"), reportDir, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("Run exit code = %d, want 2; stderr: %s", code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{"停止码: HARD_CONSTRAINT_FLOOR_EXCEEDED", "HARD-01", "505 tokens",
		"超限来源（必须停止，禁止静默截断）:", "缺口 252 tokens", "最大超限来源: HARD-01"} {
		if !strings.Contains(out, want) {
			t.Errorf("hard stdout missing %q", want)
		}
	}

	raw, err := os.ReadFile(input)
	if err != nil {
		t.Fatalf("read writeback: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("writeback JSON: %v", err)
	}
	if doc["budget_status"] != "stopped" {
		t.Errorf("budget_status = %v, want stopped", doc["budget_status"])
	}
	ol, ok := doc["overlimit_source"].(map[string]any)
	if !ok {
		t.Fatal("overlimit_source missing or wrong type")
	}
	if ol["code"] != "HARD_CONSTRAINT_FLOOR_EXCEEDED" {
		t.Errorf("overlimit code = %v", ol["code"])
	}
	sources, _ := ol["sources"].([]any)
	if len(sources) != 4 {
		t.Fatalf("sources = %d, want 4", len(sources))
	}

	// The original hard constraint texts must survive the writeback unchanged.
	var req struct {
		Locked []struct {
			ID   string `json:"id"`
			Text string `json:"text"`
			Hard bool   `json:"hard"`
		} `json:"locked"`
	}
	if err := json.Unmarshal(mustReadRepo(t, "testdata", "context-hard-overflow.input.json"), &req); err != nil {
		t.Fatal(err)
	}
	var written struct {
		Locked []struct {
			ID   string `json:"id"`
			Text string `json:"text"`
		} `json:"locked"`
	}
	if err := json.Unmarshal(raw, &written); err != nil {
		t.Fatal(err)
	}
	byID := map[string]string{}
	for _, item := range written.Locked {
		byID[item.ID] = item.Text
	}
	for _, original := range req.Locked {
		if original.Hard && byID[original.ID] != original.Text {
			t.Errorf("hard constraint %s text was modified during writeback", original.ID)
		}
	}

	page, err := os.ReadFile(filepath.Join(reportDir, "budget.html"))
	if err != nil {
		t.Fatalf("read hard page: %v", err)
	}
	html := string(page)
	for _, want := range []string{"超限停止面板", "HARD-01", "HARD-04", "HARD_CONSTRAINT_FLOOR_EXCEEDED",
		"✕ 已停止 · 硬约束/预算无法满足"} {
		if !strings.Contains(html, want) {
			t.Errorf("hard budget.html missing %q", want)
		}
	}
	reportJSON, err := os.ReadFile(filepath.Join(reportDir, "budget-report.json"))
	if err != nil {
		t.Fatalf("read hard report: %v", err)
	}
	if bytes.Contains(reportJSON, []byte(`"dispatch"`)) {
		t.Error("hard stop report must not contain dispatch")
	}
}

func TestRunMissingMockReturnsFatalCode(t *testing.T) {
	input := copyFixtureToTemp(t, "context-fit.input.json")
	var stdout, stderr bytes.Buffer
	code := Run(input, filepath.Join(t.TempDir(), "no-mock.json"), t.TempDir(), &stdout, &stderr)
	if code != 1 {
		t.Fatalf("code = %d, want 1 for missing mock", code)
	}
}

func mustReadRepo(t *testing.T, parts ...string) []byte {
	t.Helper()
	raw, err := os.ReadFile(repoPath(parts...))
	if err != nil {
		t.Fatalf("read repo file: %v", err)
	}
	return raw
}
