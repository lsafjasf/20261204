package docchunker

// Coordinate is an immutable pointer into the original source text.
// Offsets are byte offsets; line/column are derived from them.
type Coordinate struct {
	Offset int `json:"offset"`
	Line   int `json:"line"`
	Column int `json:"column"`
}

// Span marks a contiguous region of the original document.
// Coordinates are captured once and never rewritten by corrections.
type Span struct {
	Start Coordinate `json:"start"`
	End   Coordinate `json:"end"`
}

// Block kinds covered by the boundary verifier.
const (
	KindSentence = "sentence"
	KindTable    = "table"
	KindCode     = "code"
	KindFootnote = "footnote"
	KindHeading  = "heading"
)

// Block is one segmentation unit with its original-coordinate span.
type Block struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Text     string   `json:"text"`
	Span     Span     `json:"span"`
	Lines    []Span   `json:"lines,omitempty"`
	PrevID   string   `json:"prevId,omitempty"`
	NextID   string   `json:"nextId,omitempty"`
	Evidence []string `json:"evidenceIds,omitempty"`
}

// BoundaryPoint is a single boundary edge between two characters.
type BoundaryPoint struct {
	Offset    int    `json:"offset"`
	Line      int    `json:"line"`
	Column    int    `json:"column"`
	BlockID   string `json:"blockId"`
	Edge      string `json:"edge"`
	Kind      string `json:"kind"`
	Confirmed bool   `json:"confirmed"`
}

// Violation describes a failed boundary integrity check.
type Violation struct {
	BlockID string      `json:"blockId"`
	Kind    string      `json:"kind"`
	Rule    string      `json:"rule"`
	Message string      `json:"message"`
	At      *Coordinate `json:"at,omitempty"`
}

// VerificationReport aggregates verifier output for a segmentation pass.
type VerificationReport struct {
	BlockCount int         `json:"blockCount"`
	OK         bool        `json:"ok"`
	Violations []Violation `json:"violations"`
	CheckedAt  string      `json:"checkedAt"`
}

// Document holds source text plus the line-offset index used for coordinates.
type Document struct {
	Name       string
	Text       string
	lineStarts []int
}

// NewDocument builds the line index (byte offset of every line start).
func NewDocument(name, text string) *Document {
	starts := []int{0}
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' && i+1 < len(text) {
			starts = append(starts, i+1)
		}
	}
	return &Document{Name: name, Text: text, lineStarts: starts}
}

// Coord converts a byte offset into a 1-based line/column coordinate.
func (d *Document) Coord(offset int) Coordinate {
	if offset < 0 {
		offset = 0
	}
	if offset > len(d.Text) {
		offset = len(d.Text)
	}
	lo, hi := 0, len(d.lineStarts)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if d.lineStarts[mid] <= offset {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	lineStart := d.lineStarts[lo]
	return Coordinate{Offset: offset, Line: lo + 1, Column: offset - lineStart + 1}
}

// SpanOf builds a Span covering [start, end) byte offsets.
func (d *Document) SpanOf(start, end int) Span {
	return Span{Start: d.Coord(start), End: d.Coord(end)}
}
