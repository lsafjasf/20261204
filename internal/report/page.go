package report

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"time"

	"github.com/lsafjasf/20261204/contractgate/internal/compat"
)

//go:embed templates/migration.html
var migrationTemplate string

var pageFuncs = template.FuncMap{
	"add":        func(a, b int) int { return a + b },
	"yesNo":      yesNo,
	"kindCN":     kindCN,
	"decisionCN": decisionCN,
	"actualText": func(v any) string {
		if v == nil {
			return "—"
		}
		return fmt.Sprint(v)
	},
}

// PageTemplate is the parsed migration page template.
var PageTemplate = template.Must(template.New("migration").Funcs(pageFuncs).Parse(migrationTemplate))

// AllFindings exposes every finding (all pipeline stages) to the page table.
func (d PageData) AllFindings() []compat.FieldFinding {
	if d.Report == nil {
		return nil
	}
	return d.Report.Findings
}

// RenderHTML renders the migration page from result data only.
func RenderHTML(data PageData) ([]byte, error) {
	if data.GeneratedAt.IsZero() {
		data.GeneratedAt = time.Now().UTC()
	}
	var buf bytes.Buffer
	if err := PageTemplate.Execute(&buf, data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// WritePage renders and atomically writes the migration page.
func WritePage(path string, data PageData) error {
	html, err := RenderHTML(data)
	if err != nil {
		return err
	}
	return WriteBytes(path, html, 0o644)
}
