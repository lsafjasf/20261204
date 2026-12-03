package docchunker

import (
	"strings"
	"time"
)

// Verify checks sentence, table-row, code-block and footnote boundary
// integrity. It only uses the Go standard library.
func Verify(doc *Document, blocks []Block) VerificationReport {
	report := VerificationReport{BlockCount: len(blocks), CheckedAt: time.Now().UTC().Format(time.RFC3339)}
	prevEnd := 0
	for i := range blocks {
		b := &blocks[i]
		report.Violations = append(report.Violations, checkCoordinate(doc, b)...)
		if b.Span.Start.Offset < prevEnd {
			report.Violations = append(report.Violations, Violation{
				BlockID: b.ID, Kind: b.Kind, Rule: "ordering",
				Message: "block overlaps or is out of order",
			})
		}
		prevEnd = b.Span.End.Offset
		switch b.Kind {
		case KindSentence:
			report.Violations = append(report.Violations, verifySentence(b)...)
		case KindTable:
			report.Violations = append(report.Violations, verifyTable(b)...)
		case KindCode:
			report.Violations = append(report.Violations, verifyCode(b)...)
		case KindFootnote:
			report.Violations = append(report.Violations, verifyFootnote(b)...)
		}
	}
	report.OK = len(report.Violations) == 0
	return report
}

func checkCoordinate(doc *Document, b *Block) []Violation {
	var v []Violation
	s, e := b.Span.Start.Offset, b.Span.End.Offset
	if s < 0 || e > len(doc.Text) || s > e {
		v = append(v, Violation{BlockID: b.ID, Kind: b.Kind, Rule: "span-range",
			Message: "span falls outside the source document"})
		return v
	}
	if doc.Text[s:e] != b.Text {
		v = append(v, Violation{BlockID: b.ID, Kind: b.Kind, Rule: "span-text",
			Message: "block text does not match original coordinates",
			At:      &b.Span.Start})
	}
	return v
}

func verifySentence(b *Block) []Violation {
	trimmed := strings.TrimRightFunc(b.Text, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\r' || r == '\n'
	})
	if trimmed == "" {
		return nil
	}
	runes := []rune(trimmed)
	last := runes[len(runes)-1]
	if terminators[last] {
		return nil
	}
	return []Violation{{BlockID: b.ID, Kind: b.Kind, Rule: "sentence-terminator",
		Message: "sentence block does not end at a sentence terminator",
		At:      &b.Span.End}}
}

func verifyTable(b *Block) []Violation {
	var v []Violation
	rows := strings.Split(strings.TrimRight(b.Text, "\n"), "\n")
	if len(rows) < 2 {
		v = append(v, Violation{BlockID: b.ID, Kind: b.Kind, Rule: "table-structure",
			Message: "table needs a header row and a separator row"})
		return v
	}
	headerCols := strings.Count(rows[0], "|")
	if !strings.Contains(rows[1], "-") || !strings.HasPrefix(strings.TrimSpace(rows[1]), "|") {
		v = append(v, Violation{BlockID: b.ID, Kind: b.Kind, Rule: "table-separator",
			Message: "second table row must be a |---| separator"})
	}
	for idx, row := range rows {
		trimmed := strings.TrimSpace(row)
		if !strings.HasPrefix(trimmed, "|") || !strings.HasSuffix(trimmed, "|") {
			v = append(v, Violation{BlockID: b.ID, Kind: b.Kind, Rule: "table-row-boundary",
				Message: "row is missing a leading or trailing pipe"})
			continue
		}
		if strings.Count(row, "|") != headerCols {
			v = append(v, Violation{BlockID: b.ID, Kind: b.Kind, Rule: "table-row-columns",
				Message: "row column count does not match the header"})
		}
		_ = idx
	}
	return v
}

func verifyCode(b *Block) []Violation {
	lines := strings.Split(strings.TrimRight(b.Text, "\n"), "\n")
	if len(lines) < 2 || !fenceRe.MatchString(lines[0]) {
		return []Violation{{BlockID: b.ID, Kind: b.Kind, Rule: "code-open-fence",
			Message: "code block is missing its opening fence"}}
	}
	last := strings.TrimSpace(lines[len(lines)-1])
	if !strings.HasPrefix(last, "```") && !strings.HasPrefix(last, "~~~") {
		return []Violation{{BlockID: b.ID, Kind: b.Kind, Rule: "code-close-fence",
			Message: "code block is missing its closing fence",
			At:      &b.Span.End}}
	}
	return nil
}

func verifyFootnote(b *Block) []Violation {
	first := strings.TrimSpace(strings.SplitN(b.Text, "\n", 2)[0])
	if !footnoteRe.MatchString(first) {
		return []Violation{{BlockID: b.ID, Kind: b.Kind, Rule: "footnote-marker",
			Message: "footnote must start with a [^id]: definition marker",
			At:      &b.Span.Start}}
	}
	return nil
}
