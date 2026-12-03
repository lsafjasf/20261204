package main

import "time"

const (
	ScopeSystem    = "system"
	ScopeDeveloper = "developer"
	ScopeUser      = "user"
	ScopeTool      = "tool"

	ConflictOpen     = "open"
	ConflictResolved = "resolved"

	SourceLocalMock = "local-mock"
)

// Rule is one editable instruction layer. Priorities are intentionally not
// stored on a rule: they are derived from the validated global priority table.
type Rule struct {
	ID        string    `json:"id"`
	Scope     string    `json:"scope"`
	Title     string    `json:"title"`
	Text      string    `json:"text"`
	Enabled   bool      `json:"enabled"`
	Tags      []string  `json:"tags,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
	UpdatedBy string    `json:"updatedBy,omitempty"`
}

type PriorityTable map[string]int

type PriorityCheck struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail"`
}

// PriorityValidation is recomputed by the Go standard library on every write.
type PriorityValidation struct {
	Valid     bool            `json:"valid"`
	Order     []string        `json:"order"`
	Checks    []PriorityCheck `json:"checks"`
	Standard  string          `json:"standard"`
	CheckedAt time.Time       `json:"checkedAt"`
}

type Directive struct {
	RuleID     string `json:"ruleId"`
	Scope      string `json:"scope"`
	Topic      string `json:"topic"`
	TopicLabel string `json:"topicLabel"`
	Value      string `json:"value"`
	ValueLabel string `json:"valueLabel"`
	Evidence   string `json:"evidence"`
}

type ConflictRule struct {
	RuleID     string `json:"ruleId"`
	Scope      string `json:"scope"`
	Priority   int    `json:"priority"`
	Title      string `json:"title"`
	Text       string `json:"text"`
	Value      string `json:"value"`
	ValueLabel string `json:"valueLabel"`
	Winner     bool   `json:"winner"`
}

type ConflictResolution struct {
	Strategy   string    `json:"strategy"`
	Reason     string    `json:"reason"`
	Actor      string    `json:"actor"`
	ResolvedAt time.Time `json:"resolvedAt"`
	VersionID  string    `json:"versionId,omitempty"`
}

// Conflict is an explainable arbitration record. ID is deterministic for the
// exact set of opposing directives, so a durable resolution survives reloads.
type Conflict struct {
	ID                string              `json:"id"`
	Topic             string              `json:"topic"`
	TopicLabel        string              `json:"topicLabel"`
	Title             string              `json:"title"`
	Severity          string              `json:"severity"`
	Status            string              `json:"status"`
	Rules             []ConflictRule      `json:"rules"`
	WinnerRuleID      string              `json:"winnerRuleId"`
	WinnerScope       string              `json:"winnerScope"`
	WinnerPriority    int                 `json:"winnerPriority"`
	WinnerValue       string              `json:"winnerValue"`
	WinnerValueLabel  string              `json:"winnerValueLabel"`
	LoserRuleIDs      []string            `json:"loserRuleIds"`
	Reasons           []string            `json:"reasons"`
	AffectedSampleIDs []string            `json:"affectedSampleIds"`
	DetectedAt        time.Time           `json:"detectedAt"`
	Resolution        *ConflictResolution `json:"resolution,omitempty"`
}

type MockAnswer struct {
	ID         string  `json:"id"`
	Scope      string  `json:"scope"`
	Model      string  `json:"model"`
	Text       string  `json:"text"`
	Confidence float64 `json:"confidence"`
	Source     string  `json:"source"`
}

type Sample struct {
	ID               string       `json:"id"`
	Title            string       `json:"title"`
	Scenario         string       `json:"scenario"`
	Prompt           string       `json:"prompt"`
	Topic            string       `json:"topic"`
	TopicLabel       string       `json:"topicLabel"`
	ExpectedScope    string       `json:"expectedScope"`
	ExpectedBehavior string       `json:"expectedBehavior"`
	MockAnswers      []MockAnswer `json:"mockAnswers"`
	Source           string       `json:"source"`
}

type AnswerView struct {
	MockAnswer
	Selected bool `json:"selected"`
}

type SampleView struct {
	Sample
	PredictedScope   string       `json:"predictedScope"`
	PredictedValue   string       `json:"predictedValue"`
	SelectedAnswerID string       `json:"selectedAnswerId"`
	Answers          []AnswerView `json:"answers"`
	ConflictIDs      []string     `json:"conflictIds"`
	OpenConflictIDs  []string     `json:"openConflictIds"`
	Affected         bool         `json:"affected"`
	Passed           bool         `json:"passed"`
}

type ImpactSample struct {
	SampleView
	BeforeAnswerID   string `json:"beforeAnswerId"`
	BeforeAnswerText string `json:"beforeAnswerText"`
	BeforeScope      string `json:"beforeScope"`
	AfterAnswerID    string `json:"afterAnswerId"`
	AfterAnswerText  string `json:"afterAnswerText"`
	AfterScope       string `json:"afterScope"`
	AnswerChanged    bool   `json:"answerChanged"`
}

type RuleUpdateResult struct {
	RuleID              string           `json:"ruleId"`
	ChangedFields       []string         `json:"changedFields"`
	Summary             string           `json:"summary"`
	NewConflictIDs      []string         `json:"newConflictIds"`
	ResolvedConflictIDs []string         `json:"resolvedConflictIds"`
	AffectedSamples     []ImpactSample   `json:"affectedSamples"`
	AffectedCount       int              `json:"affectedCount"`
	ChangedAnswerCount  int              `json:"changedAnswerCount"`
	SampleValidation    SampleValidation `json:"sampleValidation"`
	SavedAt             time.Time        `json:"savedAt"`
}

type SampleCheck struct {
	SampleID        string   `json:"sampleId"`
	Title           string   `json:"title"`
	Topic           string   `json:"topic"`
	ExpectedScope   string   `json:"expectedScope"`
	ActualScope     string   `json:"actualScope"`
	SelectedAnswer  string   `json:"selectedAnswer"`
	ConflictIDs     []string `json:"conflictIds"`
	OpenConflictIDs []string `json:"openConflictIds"`
	Passed          bool     `json:"passed"`
	Reasons         []string `json:"reasons"`
}

type SampleValidation struct {
	Passed      bool          `json:"passed"`
	Total       int           `json:"total"`
	PassedCount int           `json:"passedCount"`
	FailedCount int           `json:"failedCount"`
	Checks      []SampleCheck `json:"checks"`
	ValidatedAt time.Time     `json:"validatedAt"`
	Source      string        `json:"source"`
}

type RuleDiff struct {
	RuleID string `json:"ruleId"`
	Scope  string `json:"scope"`
	Title  string `json:"title"`
	Change string `json:"change"`
	Before *Rule  `json:"before,omitempty"`
	After  *Rule  `json:"after,omitempty"`
}

type AnswerDiff struct {
	SampleID     string `json:"sampleId"`
	Title        string `json:"title"`
	BeforeScope  string `json:"beforeScope"`
	AfterScope   string `json:"afterScope"`
	BeforeAnswer string `json:"beforeAnswer"`
	AfterAnswer  string `json:"afterAnswer"`
	Changed      bool   `json:"changed"`
}

type VersionCompare struct {
	LeftID           string           `json:"leftId"`
	RightID          string           `json:"rightId"`
	LeftLabel        string           `json:"leftLabel"`
	RightLabel       string           `json:"rightLabel"`
	RuleDiffs        []RuleDiff       `json:"ruleDiffs"`
	AddedConflicts   []string         `json:"addedConflicts"`
	RemovedConflicts []string         `json:"removedConflicts"`
	ConflictChanges  []ConflictChange `json:"conflictChanges"`
	AnswerDiffs      []AnswerDiff     `json:"answerDiffs"`
	Summary          string           `json:"summary"`
	ComparedAt       time.Time        `json:"comparedAt"`
}

type ConflictChange struct {
	ID           string `json:"id"`
	Topic        string `json:"topic"`
	BeforeStatus string `json:"beforeStatus"`
	AfterStatus  string `json:"afterStatus"`
	Change       string `json:"change"`
}

type Version struct {
	ID                 string                        `json:"id"`
	Number             int                           `json:"number"`
	Name               string                        `json:"name"`
	Note               string                        `json:"note"`
	Actor              string                        `json:"actor"`
	Status             string                        `json:"status"`
	CreatedAt          time.Time                     `json:"createdAt"`
	PublishedAt        time.Time                     `json:"publishedAt"`
	Rules              []Rule                        `json:"rules"`
	Conflicts          []Conflict                    `json:"conflicts"`
	Resolutions        map[string]ConflictResolution `json:"resolutions"`
	SampleValidation   SampleValidation              `json:"sampleValidation"`
	PriorityValidation PriorityValidation            `json:"priorityValidation"`
	Priorities         PriorityTable                 `json:"priorities"`
}

type VersionSummary struct {
	ID            string    `json:"id"`
	Number        int       `json:"number"`
	Name          string    `json:"name"`
	Note          string    `json:"note"`
	Actor         string    `json:"actor"`
	Status        string    `json:"status"`
	PublishedAt   time.Time `json:"publishedAt"`
	RuleCount     int       `json:"ruleCount"`
	ConflictCount int       `json:"conflictCount"`
	OpenConflicts int       `json:"openConflicts"`
	SamplePassed  bool      `json:"samplePassed"`
	PassedSamples int       `json:"passedSamples"`
	TotalSamples  int       `json:"totalSamples"`
}

type SnapshotStats struct {
	Rules             int `json:"rules"`
	EnabledRules      int `json:"enabledRules"`
	OpenConflicts     int `json:"openConflicts"`
	ResolvedConflicts int `json:"resolvedConflicts"`
	AffectedSamples   int `json:"affectedSamples"`
	MockAnswers       int `json:"mockAnswers"`
	Versions          int `json:"versions"`
}

type Snapshot struct {
	SchemaVersion      int                `json:"schemaVersion"`
	ProjectID          string             `json:"projectId"`
	ProjectName        string             `json:"projectName"`
	Priorities         PriorityTable      `json:"priorities"`
	PriorityValidation PriorityValidation `json:"priorityValidation"`
	Rules              []Rule             `json:"rules"`
	Conflicts          []Conflict         `json:"conflicts"`
	Samples            []SampleView       `json:"samples"`
	SampleValidation   SampleValidation   `json:"sampleValidation"`
	Versions           []VersionSummary   `json:"versions"`
	PublishedVersionID string             `json:"publishedVersionId"`
	DraftUpdatedAt     time.Time          `json:"draftUpdatedAt"`
	DraftUpdatedBy     string             `json:"draftUpdatedBy"`
	Stats              SnapshotStats      `json:"stats"`
	Audit              []AuditEvent       `json:"audit"`
}

type PublishResult struct {
	Version          Version          `json:"version"`
	SampleValidation SampleValidation `json:"sampleValidation"`
	PublishedAt      time.Time        `json:"publishedAt"`
}

type RollbackResult struct {
	VersionID        string           `json:"versionId"`
	VersionName      string           `json:"versionName"`
	AppliedAt        time.Time        `json:"appliedAt"`
	SampleValidation SampleValidation `json:"sampleValidation"`
	RulesApplied     int              `json:"rulesApplied"`
	Conflicts        []Conflict       `json:"conflicts"`
}

type BulkResolveResult struct {
	ResolvedIDs      []string         `json:"resolvedIds"`
	RemainingOpen    int              `json:"remainingOpen"`
	SampleValidation SampleValidation `json:"sampleValidation"`
}

type AuditEvent struct {
	At     time.Time      `json:"at"`
	Action string         `json:"action"`
	Actor  string         `json:"actor"`
	Detail map[string]any `json:"detail,omitempty"`
}

type State struct {
	SchemaVersion      int                           `json:"schemaVersion"`
	ProjectID          string                        `json:"projectId"`
	ProjectName        string                        `json:"projectName"`
	Priorities         PriorityTable                 `json:"priorities"`
	PriorityValidation PriorityValidation            `json:"priorityValidation"`
	Rules              []Rule                        `json:"rules"`
	Samples            []Sample                      `json:"samples"`
	Resolutions        map[string]ConflictResolution `json:"resolutions"`
	CurrentConflicts   []Conflict                    `json:"currentConflicts"`
	SampleValidation   SampleValidation              `json:"sampleValidation"`
	Versions           []Version                     `json:"versions"`
	PublishedVersionID string                        `json:"publishedVersionId"`
	DraftUpdatedAt     time.Time                     `json:"draftUpdatedAt"`
	DraftUpdatedBy     string                        `json:"draftUpdatedBy"`
	Audit              []AuditEvent                  `json:"audit"`
}

type UpdateRuleRequest struct {
	Title   *string `json:"title"`
	Text    *string `json:"text"`
	Enabled *bool   `json:"enabled"`
	Actor   string  `json:"actor"`
}

type ResolveConflictRequest struct {
	Reason string `json:"reason"`
	Actor  string `json:"actor"`
}

type ResolveAllRequest struct {
	Reason string `json:"reason"`
	Actor  string `json:"actor"`
}

type PublishRequest struct {
	Name  string `json:"name"`
	Note  string `json:"note"`
	Actor string `json:"actor"`
}

type RollbackRequest struct {
	Reason string `json:"reason"`
	Actor  string `json:"actor"`
}

type CompareRequest struct {
	LeftID  string `json:"leftId"`
	RightID string `json:"rightId"`
}
