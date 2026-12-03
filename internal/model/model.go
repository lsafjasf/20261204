package model

import "time"

const (
	FormatText     = "text"
	FormatMarkdown = "markdown"
	FormatPDF      = "pdf"
	FormatDOCX     = "docx"
	FormatZIP      = "zip"
	FormatUnknown  = "unknown"
)

const (
	RunPrimarySuccess       = "primary_success"
	RunCompatibilitySuccess = "compatibility_success"
	RunFailed               = "failed"
)

const (
	ParserKindPrimary       = "primary"
	ParserKindCompatibility = "compatibility"
)

type ParserRef struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Kind    string `json:"kind"`
}

type DamageRange struct {
	Kind        string `json:"kind"`
	Detail      string `json:"detail"`
	StartByte   int64  `json:"startByte"`
	EndByte     int64  `json:"endByte"`
	StartLine   int    `json:"startLine,omitempty"`
	EndLine     int    `json:"endLine,omitempty"`
	Entry       string `json:"entry,omitempty"`
	EntryOffset int64  `json:"entryOffset,omitempty"`
}

type EncryptionFinding struct {
	Encrypted bool   `json:"encrypted"`
	Method    string `json:"method,omitempty"`
	Evidence  string `json:"evidence,omitempty"`
	Offset    int64  `json:"offset,omitempty"`
}

type Detection struct {
	Format           string            `json:"format"`
	MediaType        string            `json:"mediaType"`
	Confidence       float64           `json:"confidence"`
	RecognizedBy     string            `json:"recognizedBy"`
	RecognitionNotes []string          `json:"recognitionNotes,omitempty"`
	Encryption       EncryptionFinding `json:"encryption"`
	Damage           []DamageRange     `json:"damage"`
	DamageDetected   bool              `json:"damageDetected"`
	Size             int64             `json:"size"`
	SHA256           string            `json:"sha256"`
	DetectedAt       time.Time         `json:"detectedAt"`
}

type ParserSelection struct {
	Primary       ParserRef `json:"primary"`
	Compatibility ParserRef `json:"compatibility"`
	Rationale     []string  `json:"rationale"`
	MockSource    string    `json:"mockSource"`
	SelectedAt    time.Time `json:"selectedAt"`
}

type FailureLocation struct {
	ByteOffset  int64  `json:"byteOffset,omitempty"`
	Line        int    `json:"line,omitempty"`
	Column      int    `json:"column,omitempty"`
	Entry       string `json:"entry,omitempty"`
	EntryOffset int64  `json:"entryOffset,omitempty"`
	Region      string `json:"region,omitempty"`
}

type Failure struct {
	Parser   ParserRef       `json:"parser"`
	Stage    string          `json:"stage"`
	Code     string          `json:"code"`
	Message  string          `json:"message"`
	Location FailureLocation `json:"location"`
	At       time.Time       `json:"at"`
}

type Attempt struct {
	Parser      ParserRef `json:"parser"`
	Status      string    `json:"status"`
	Output      string    `json:"output,omitempty"`
	Failure     *Failure  `json:"failure,omitempty"`
	StartedAt   time.Time `json:"startedAt"`
	CompletedAt time.Time `json:"completedAt"`
}

const (
	DifferenceCompatibilityOnly = "compatibility_only"
	DifferenceAdded             = "added"
	DifferenceRemoved           = "removed"
	DifferenceChanged           = "changed"
)

type Difference struct {
	Kind              string `json:"kind"`
	PrimaryLine       int    `json:"primaryLine,omitempty"`
	CompatibilityLine int    `json:"compatibilityLine,omitempty"`
	PrimaryText       string `json:"primaryText,omitempty"`
	CompatibilityText string `json:"compatibilityText,omitempty"`
}

type DiffSummary struct {
	Total             int `json:"total"`
	Added             int `json:"added"`
	Removed           int `json:"removed"`
	Changed           int `json:"changed"`
	CompatibilityOnly int `json:"compatibilityOnly"`
}

type Run struct {
	ID            string          `json:"id"`
	DocumentID    string          `json:"documentId"`
	Revision      int             `json:"revision"`
	Status        string          `json:"status"`
	Selection     ParserSelection `json:"selection"`
	Primary       Attempt         `json:"primary"`
	Compatibility *Attempt        `json:"compatibility,omitempty"`
	Differences   []Difference    `json:"differences"`
	DiffSummary   DiffSummary     `json:"diffSummary"`
	StartedAt     time.Time       `json:"startedAt"`
	CompletedAt   time.Time       `json:"completedAt"`
}

type Rollback struct {
	ID              string    `json:"id"`
	DocumentID      string    `json:"documentId"`
	FromRunID       string    `json:"fromRunId"`
	ToRunID         string    `json:"toRunId"`
	Note            string    `json:"note,omitempty"`
	DifferenceCount int       `json:"differenceCount"`
	At              time.Time `json:"at"`
}

type Document struct {
	ID           string    `json:"id"`
	FileName     string    `json:"fileName"`
	SourcePath   string    `json:"sourcePath,omitempty"`
	Size         int64     `json:"size"`
	SHA256       string    `json:"sha256"`
	Detection    Detection `json:"detection"`
	CurrentRunID string    `json:"currentRunId"`
	RunIDs       []string  `json:"runIds"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type State struct {
	Version   int                  `json:"version"`
	Documents map[string]*Document `json:"documents"`
	Runs      map[string]*Run      `json:"runs"`
	Rollbacks []Rollback           `json:"rollbacks"`
}

type DocumentView struct {
	Document
	CurrentRun *Run       `json:"currentRun,omitempty"`
	Runs       []*Run     `json:"runs"`
	Rollbacks  []Rollback `json:"rollbacks,omitempty"`
}
