package review

import "time"

// Sample is one fixed test-set case.
type Sample struct {
	ID       string `json:"id"`
	Language string `json:"language"`
	Region   string `json:"region"`
	TaskType string `json:"taskType"`
	Prompt   string `json:"prompt"`
}

// Locale is a language/region combination covered by the test set.
func (s Sample) Locale() string {
	if s.Region == "" {
		return s.Language
	}
	return s.Language + "-" + s.Region
}

// ForbiddenTerm marks a wording that must not appear for a language.
type ForbiddenTerm struct {
	Term   string `json:"term"`
	Reason string `json:"reason"`
}

// GlossaryEntry is one approved term for a language.
type GlossaryEntry struct {
	Language  string          `json:"language"`
	Canonical string          `json:"canonical"`
	Region    string          `json:"region,omitempty"`
	Forbidden []ForbiddenTerm `json:"forbidden,omitempty"`
}

// LanguageConfig is a candidate prompt configuration under review.
type LanguageConfig struct {
	Language  string `json:"language"`
	Region    string `json:"region"`
	PromptVer string `json:"promptVersion"`
}

func (c LanguageConfig) Locale() string {
	if c.Region == "" {
		return c.Language
	}
	return c.Language + "-" + c.Region
}

// Candidate is the full candidate set for a review round.
type Candidate struct {
	Version   string           `json:"version"`
	CreatedAt time.Time        `json:"createdAt"`
	Configs   []LanguageConfig `json:"configs"`
}

// Thresholds gate whether a review can be approved.
type Thresholds struct {
	MinPassRate       float64 `json:"minPassRate"`
	MaxRefusalDiffPct float64 `json:"maxRefusalDiffPct"`
	MaxTermConflicts  int     `json:"maxTermConflicts"`
}

// MockResult is the locally generated baseline/candidate response pair.
type MockResult struct {
	SampleID         string `json:"sampleId"`
	Locale           string `json:"locale"`
	TaskType         string `json:"taskType"`
	BaselineOutput   string `json:"baselineOutput"`
	CandidateOutput  string `json:"candidateOutput"`
	BaselineRefused  bool   `json:"baselineRefused"`
	CandidateRefused bool   `json:"candidateRefused"`
	Passed           bool   `json:"passed"`
	Reason           string `json:"reason,omitempty"`
}

// RefusalDiff describes a single fixed sample with divergent refusal.
type RefusalDiff struct {
	SampleID         string `json:"sampleId"`
	Locale           string `json:"locale"`
	TaskType         string `json:"taskType"`
	BaselineRefused  bool   `json:"baselineRefused"`
	CandidateRefused bool   `json:"candidateRefused"`
	Kind             string `json:"kind"` // new_refusal | removed_refusal
}

// TermConflict is a glossary violation found in a candidate output.
type TermConflict struct {
	SampleID string `json:"sampleId"`
	Locale   string `json:"locale"`
	TaskType string `json:"taskType"`
	Term     string `json:"term"`
	Reason   string `json:"reason"`
	Output   string `json:"output"`
}

// CoverageCell is one language/region/taskType cell of the fixed test set.
type CoverageCell struct {
	Language string `json:"language"`
	Region   string `json:"region"`
	Locale   string `json:"locale"`
	TaskType string `json:"taskType"`
	Samples  int    `json:"samples"`
}

// GroupReport aggregates pass rate, conflicts and refusal diffs for a key.
type GroupReport struct {
	Key               string         `json:"key"`
	Language          string         `json:"language"`
	Region            string         `json:"region,omitempty"`
	TaskType          string         `json:"taskType,omitempty"`
	Total             int            `json:"total"`
	Passed            int            `json:"passed"`
	PassRate          float64        `json:"passRate"`
	RefusalDiffs      []RefusalDiff  `json:"refusalDiffs"`
	RefusalDiffCount  int            `json:"refusalDiffCount"`
	RefusalDiffPct    float64        `json:"refusalDiffPct"`
	TermConflicts     []TermConflict `json:"termConflicts"`
	TermConflictCount int            `json:"termConflictCount"`
}

// LanguageStatus is the per-language gating result.
type LanguageStatus struct {
	Language     string   `json:"language"`
	Region       string   `json:"region"`
	Locale       string   `json:"locale"`
	PromptVer    string   `json:"promptVersion"`
	SampleCount  int      `json:"sampleCount"`
	Eligible     bool     `json:"eligible"`
	BlockReasons []string `json:"blockReasons"`
}

// ReviewReport is the full output of a review round.
type ReviewReport struct {
	ID             string           `json:"id"`
	Candidate      Candidate        `json:"candidate"`
	GeneratedAt    time.Time        `json:"generatedAt"`
	Thresholds     Thresholds       `json:"thresholds"`
	Coverage       []CoverageCell   `json:"coverage"`
	Results        []MockResult     `json:"results"`
	ByLanguage     []GroupReport    `json:"byLanguage"`
	ByRegion       []GroupReport    `json:"byRegion"`
	ByTaskType     []GroupReport    `json:"byTaskType"`
	RefusalDiffs   []RefusalDiff    `json:"refusalDiffs"`
	TermConflicts  []TermConflict   `json:"termConflicts"`
	LanguageStatus []LanguageStatus `json:"languageStatus"`
	Approved       bool             `json:"approved"`
	BlockReasons   []string         `json:"blockReasons"`
}

// Manifest is a versioned, per-language rollback-safe configuration list.
type Manifest struct {
	ManifestID  string           `json:"manifestId"`
	ReviewID    string           `json:"reviewId"`
	SourceVer   string           `json:"sourceVersion"`
	CreatedAt   time.Time        `json:"createdAt"`
	Approved    bool             `json:"approved"`
	Configs     []LanguageConfig `json:"configs"`
	Checksum    string           `json:"checksum"`
	Predecessor string           `json:"predecessor,omitempty"`
	Notes       []string         `json:"notes,omitempty"`
}
