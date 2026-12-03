package docchunker

import (
	"regexp"
	"strings"
)

var (
	fenceRe    = regexp.MustCompile(`^(\s*)(` + "```" + `|~~~)`)
	footnoteRe = regexp.MustCompile(`^\[\^[^\]]+\]:\s*\S`)
	headingRe  = regexp.MustCompile(`^#{1,6}\s+\S`)
	abbrSet    = map[string]bool{
		"mr.": true, "mrs.": true, "ms.": true, "dr.": true, "vs.": true,
		"etc.": true, "e.g.": true, "i.e.": true, "no.": true, "fig.": true,
	}
)

type lineSeg struct {
	start int
	text  string
}

func splitLines(text string) []lineSeg {
	out := []lineSeg{}
	start := 0
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			out = append(out, lineSeg{start: start, text: text[start:i]})
			start = i + 1
		}
	}
	out = append(out, lineSeg{start: start, text: text[start:]})
	return out
}

// Segment walks the document line by line and emits boundary-typed blocks.
// All spans reference byte offsets in the original document.
func Segment(doc *Document) []Block {
	lines := splitLines(doc.Text)
	blocks := []Block{}
	for i := 0; i < len(lines); i++ {
		ln := lines[i]
		trimmed := strings.TrimSpace(ln.text)
		switch {
		case trimmed == "":
			continue
		case fenceRe.MatchString(ln.text):
			j := i + 1
			for j < len(lines) && !fenceRe.MatchString(lines[j].text) {
				j++
			}
			endLine := i
			if j < len(lines) {
				endLine = j
			}
			blocks = append(blocks, makeBlock(doc, lines, i, endLine, KindCode))
			i = endLine
		case strings.HasPrefix(trimmed, "|"):
			j := i + 1
			for j < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[j].text), "|") {
				j++
			}
			blocks = append(blocks, makeBlock(doc, lines, i, j-1, KindTable))
			i = j - 1
		case footnoteRe.MatchString(trimmed):
			blocks = append(blocks, makeBlock(doc, lines, i, i, KindFootnote))
		case headingRe.MatchString(trimmed):
			blocks = append(blocks, makeBlock(doc, lines, i, i, KindHeading))
		default:
			j := i + 1
			for j < len(lines) && isParagraphLine(lines[j].text) {
				j++
			}
			pStart, pEnd := lines[i].start, lineEnd(lines[j-1])
			blocks = append(blocks, splitSentences(doc, doc.Text[pStart:pEnd], pStart)...)
			i = j - 1
		}
	}
	AssignIDs(blocks)
	linkNeighbors(blocks)
	return blocks
}

func isParagraphLine(s string) bool {
	t := strings.TrimSpace(s)
	if t == "" || fenceRe.MatchString(s) || footnoteRe.MatchString(t) || headingRe.MatchString(t) {
		return false
	}
	if strings.HasPrefix(t, "|") {
		return false
	}
	return true
}

func lineEnd(ln lineSeg) int {
	return ln.start + len(ln.text)
}

func makeBlock(doc *Document, lines []lineSeg, first, last int, kind string) Block {
	start := lines[first].start
	end := lineEnd(lines[last])
	rowSpans := make([]Span, 0, last-first+1)
	for k := first; k <= last; k++ {
		rowSpans = append(rowSpans, doc.SpanOf(lines[k].start, lineEnd(lines[k])))
	}
	return Block{
		Kind:  kind,
		Text:  doc.Text[start:end],
		Span:  doc.SpanOf(start, end),
		Lines: rowSpans,
	}
}

// AssignIDs gives blocks stable sequential IDs B0001, B0002, ...
func AssignIDs(blocks []Block) {
	for i := range blocks {
		blocks[i].ID = blockID(i)
	}
}

func blockID(i int) string {
	return "B" + strings.Repeat("0", 4-len(itoa(i+1))) + itoa(i+1)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	pos := len(b)
	for n > 0 {
		pos--
		b[pos] = byte('0' + n%10)
		n /= 10
	}
	return string(b[pos:])
}

func linkNeighbors(blocks []Block) {
	for i := range blocks {
		if i > 0 {
			blocks[i].PrevID = blocks[i-1].ID
		}
		if i+1 < len(blocks) {
			blocks[i].NextID = blocks[i+1].ID
		}
	}
}
