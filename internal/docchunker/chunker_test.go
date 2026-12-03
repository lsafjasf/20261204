package docchunker

import (
	"os"
	"testing"
)

func TestSegmentAndVerifySample(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sample.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := NewDocument("sample.md", string(data))
	blocks := Segment(doc)
	if len(blocks) == 0 {
		t.Fatal("expected blocks")
	}

	kinds := map[string]bool{}
	for _, b := range blocks {
		kinds[b.Kind] = true
		if doc.Text[b.Span.Start.Offset:b.Span.End.Offset] != b.Text {
			t.Fatalf("block %s text does not match its coordinates", b.ID)
		}
	}
	for _, want := range []string{KindSentence, KindTable, KindCode, KindFootnote, KindHeading} {
		if !kinds[want] {
			t.Fatalf("missing block kind %s, got %v", want, kinds)
		}
	}

	report := Verify(doc, blocks)
	for _, v := range report.Violations {
		t.Errorf("unexpected violation: %+v", v)
	}
	if !report.OK {
		t.Fatal("expected clean verification report")
	}
}

func TestSentenceSplitterKeepsCoordinates(t *testing.T) {
	text := "第一句。第二句 e.g. 缩写。Third sentence! Fourth?"
	doc := NewDocument("inline.md", text)
	blocks := splitSentences(doc, text, 0)
	if len(blocks) != 4 {
		t.Fatalf("want 4 sentences, got %d: %+v", len(blocks), blocks)
	}
	covered := make([]bool, len(text))
	for _, b := range blocks {
		if doc.Text[b.Span.Start.Offset:b.Span.End.Offset] != b.Text {
			t.Fatalf("coordinate mismatch for %q", b.Text)
		}
		for off := b.Span.Start.Offset; off < b.Span.End.Offset; off++ {
			covered[off] = true
		}
	}
	for off, ok := range covered {
		if !ok && text[off] != ' ' && text[off] != '\t' && text[off] != '\n' {
			t.Fatalf("non-whitespace byte at %d is not covered by any sentence", off)
		}
	}
}

func TestCoordinatesRoundTrip(t *testing.T) {
	text := "line one\nline two\nline three"
	doc := NewDocument("c.md", text)
	c := doc.Coord(10)
	if c.Line != 2 {
		t.Fatalf("want line 2, got %d", c.Line)
	}
	span := doc.SpanOf(9, 17)
	if got := text[span.Start.Offset:span.End.Offset]; got != "line two" {
		t.Fatalf("span mismatch %q", got)
	}
}
