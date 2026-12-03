package experiment

import "time"

const (
	VariantA = "A"
	VariantB = "B"

	SchemaVersion         = 1
	MinSamplesPerVariant  = 30
	DefaultTrafficPercent = 50
	DefaultTopK           = 6
	MaxQuestionRunes      = 500
	MaxNoteRunes          = 200
)

type RetrievalConfig struct {
	Name        string `json:"name"`
	Strategy    string `json:"strategy"`
	TopK        int    `json:"top_k"`
	Description string `json:"description,omitempty"`
}

type ExperimentVersion struct {
	ID           string                     `json:"id"`
	CreatedAt    time.Time                  `json:"created_at"`
	Note         string                     `json:"note"`
	TrafficSplit map[string]int             `json:"traffic_split"`
	Configs      map[string]RetrievalConfig `json:"configs"`
}

type Session struct {
	ID               string    `json:"id"`
	UserID           string    `json:"user_id"`
	Variant          string    `json:"variant"`
	AssignmentBucket int       `json:"assignment_bucket"`
	CreatedAt        time.Time `json:"created_at"`
}

type EvidenceItem struct {
	DocumentID string  `json:"document_id"`
	Title      string  `json:"title"`
	Snippet    string  `json:"snippet"`
	Score      float64 `json:"score"`
}

type EvidenceSample struct {
	Coverage  float64        `json:"coverage"`
	Retrieved []EvidenceItem `json:"retrieved"`
	Rationale string         `json:"rationale"`
}

type QualitySample struct {
	Score     float64 `json:"score"`
	Rationale string  `json:"rationale"`
	Answer    string  `json:"answer"`
}

type CostSample struct {
	USD       float64 `json:"usd"`
	LatencyMS int     `json:"latency_ms"`
	InputTok  int     `json:"input_tokens"`
	OutputTok int     `json:"output_tokens"`
}

type Result struct {
	ID        string          `json:"id"`
	SessionID string          `json:"session_id"`
	UserID    string          `json:"user_id"`
	VersionID string          `json:"version_id"`
	Variant   string          `json:"variant"`
	Question  string          `json:"question"`
	Config    RetrievalConfig `json:"config"`
	Evidence  EvidenceSample  `json:"evidence"`
	Quality   QualitySample   `json:"quality"`
	Cost      CostSample      `json:"cost"`
	CreatedAt time.Time       `json:"created_at"`
}

type State struct {
	SchemaVersion  int                 `json:"schema_version"`
	CreatedAt      time.Time           `json:"created_at"`
	UpdatedAt      time.Time           `json:"updated_at"`
	CurrentVersion string              `json:"current_version"`
	Versions       []ExperimentVersion `json:"versions"`
	Sessions       map[string]Session  `json:"sessions"`
	Results        []Result            `json:"results"`
}
