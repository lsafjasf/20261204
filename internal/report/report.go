// Package report renders the self-contained Chinese budget page and the
// budget-report.json document. The HTML template is embedded with go:embed
// and rendered with html/template; all styling is inline and there are no
// external scripts, fonts or CDN dependencies.
package report

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"text/template"

	"contextbudget/internal/atomicfile"
	"contextbudget/internal/planner"
)

//go:embed templates/budget.html
var templateFS embed.FS

// pageData is the view model for budget.html.
type pageData struct {
	Report     *planner.Report
	StatusKind string
	StatusText string
	Stop       *planner.OverlimitSource
	Dispatch   *planner.Dispatch
	LockedPct  int
	GoalPct    int
	HistoryPct int
	BudgetPct  int
}

var budgetTemplate = template.Must(template.New("budget.html").Funcs(template.FuncMap{
	"fingerprint": func(sum string) string {
		if len(sum) >= 12 {
			return sum[:12]
		}
		return sum
	},
	"sub": func(a, b int) int { return a - b },
	"roundLabel": func(round int) string {
		if round == 0 {
			return "-"
		}
		return strconv.Itoa(round)
	},
}).ParseFS(templateFS, "templates/budget.html"))

// WriteJSON writes budget-report.json with two-space indentation and without
// HTML escaping so Chinese text stays directly readable.
func WriteJSON(path string, r *planner.Report) error {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(r); err != nil {
		return fmt.Errorf("encode report json: %w", err)
	}
	if err := atomicfile.Write(path, buffer.Bytes(), 0o644); err != nil {
		return err
	}
	return nil
}

func percent(part, whole int) int {
	if whole <= 0 {
		return 0
	}
	return int(float64(part) * 100 / float64(whole))
}

// WriteHTML renders the embedded template to the self-contained budget page.
func WriteHTML(path string, r *planner.Report) error {
	data := pageData{
		Report:     r,
		Stop:       r.OverlimitSource,
		Dispatch:   r.Dispatch,
		LockedPct:  percent(r.Compression.Final.LockedTokens, r.Model.ContextWindow),
		GoalPct:    percent(r.Compression.Final.GoalTokens, r.Model.ContextWindow),
		HistoryPct: percent(r.Compression.Final.HistoryTokens, r.Model.ContextWindow),
		BudgetPct:  percent(r.Budget.InputAllowanceTokens, r.Model.ContextWindow),
	}
	if r.Status == planner.StatusReady {
		data.StatusKind = "ok"
		data.StatusText = "✓ 预算满足 · 放行请求"
	} else {
		data.StatusKind = "bad"
		data.StatusText = "✕ 已停止 · 硬约束/预算无法满足"
	}
	var buffer bytes.Buffer
	if err := budgetTemplate.Execute(&buffer, data); err != nil {
		return fmt.Errorf("render budget html: %w", err)
	}
	if err := atomicfile.Write(path, buffer.Bytes(), 0o644); err != nil {
		return err
	}
	return nil
}

// WriteAll writes both report artifacts into reportDir.
func WriteAll(reportDir string, r *planner.Report) (jsonPath, htmlPath string, err error) {
	if mkErr := os.MkdirAll(reportDir, 0o755); mkErr != nil {
		return "", "", fmt.Errorf("create report dir: %w", mkErr)
	}
	jsonPath = filepath.Join(reportDir, "budget-report.json")
	htmlPath = filepath.Join(reportDir, "budget.html")
	if err := WriteJSON(jsonPath, r); err != nil {
		return "", "", err
	}
	if err := WriteHTML(htmlPath, r); err != nil {
		return "", "", err
	}
	return jsonPath, htmlPath, nil
}
