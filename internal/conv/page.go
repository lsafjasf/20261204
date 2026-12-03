package conv

import (
	"bytes"
	"html/template"
	"time"
)

// PageData is the view model for the self-contained before/after diff page.
type PageData struct {
	GeneratedAt time.Time
	Records     []CompressionRecord
	Locked      LockedMessagesFile
	Versions    SummaryVersionsFile
}

// RenderDiffPage renders diff.html from persisted compression records plus the
// locked-message and summary-version artifacts. All styling is inline; the
// page has no external dependencies.
func RenderDiffPage(data PageData) ([]byte, error) {
	funcs := template.FuncMap{
		"diffSymbol": diffSymbol,
	}
	tmpl, err := template.New("diffpage").Funcs(funcs).Parse(diffPageTemplate)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func diffSymbol(t OpType) string {
	switch t {
	case OpInsert:
		return "+"
	case OpDelete:
		return "-"
	default:
		return " "
	}
}

// BuildPageData assembles PageData from the three persisted JSON artifacts.
func BuildPageData(diffs CompressionDiffFile, locked LockedMessagesFile, versions SummaryVersionsFile, now time.Time) PageData {
	return PageData{
		GeneratedAt: now,
		Records:     diffs.Records,
		Locked:      locked,
		Versions:    versions,
	}
}
