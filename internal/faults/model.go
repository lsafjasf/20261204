package faults

import (
	"encoding/json"
	"fmt"
	"time"
)

const SchemaVersion = 1

type FailureKind string

const (
	FailureUnresolved       FailureKind = "unresolved"
	FailureNoMatch          FailureKind = "no_match"
	FailurePermissionDenied FailureKind = "permission_denied"
	FailureIndexMissing     FailureKind = "index_missing"
	FailureRerankError      FailureKind = "rerank_error"
)

var FailureKinds = []FailureKind{
	FailureUnresolved,
	FailureNoMatch,
	FailurePermissionDenied,
	FailureIndexMissing,
	FailureRerankError,
}

func (k FailureKind) Label() string {
	switch k {
	case FailureUnresolved:
		return "查询未解析"
	case FailureNoMatch:
		return "无匹配结果"
	case FailurePermissionDenied:
		return "权限拒绝"
	case FailureIndexMissing:
		return "索引缺失"
	case FailureRerankError:
		return "重排异常"
	default:
		return string(k)
	}
}

func (k FailureKind) Valid() bool {
	for _, candidate := range FailureKinds {
		if k == candidate {
			return true
		}
	}
	return false
}

type StageName string

const (
	StageParse       StageName = "parse"
	StageIndexLookup StageName = "index_lookup"
	StageAuthorize   StageName = "authorize"
	StageRetrieve    StageName = "retrieve"
	StageRerank      StageName = "rerank"
)

var StageOrder = []StageName{
	StageParse,
	StageIndexLookup,
	StageAuthorize,
	StageRetrieve,
	StageRerank,
}

func (s StageName) Label() string {
	switch s {
	case StageParse:
		return "查询解析"
	case StageIndexLookup:
		return "索引定位"
	case StageAuthorize:
		return "权限校验"
	case StageRetrieve:
		return "召回检索"
	case StageRerank:
		return "重排"
	default:
		return string(s)
	}
}

func (s StageName) Valid() bool {
	for _, candidate := range StageOrder {
		if s == candidate {
			return true
		}
	}
	return false
}

type StageStatus string

const (
	StageStatusOK      StageStatus = "ok"
	StageStatusFailed  StageStatus = "failed"
	StageStatusReused  StageStatus = "reused"
	StageStatusSkipped StageStatus = "skipped"
)

type Outcome string

const (
	OutcomeSuccess Outcome = "success"
	OutcomeFailure Outcome = "failure"
)

type EvidenceStatus string

const (
	EvidenceOpen         EvidenceStatus = "open"
	EvidenceRepaired     EvidenceStatus = "repaired"
	EvidenceRepairFailed EvidenceStatus = "repair_failed"
)

type SearchRequest struct {
	Query      string `json:"query"`
	Index      string `json:"index"`
	Tenant     string `json:"tenant"`
	RerankMode string `json:"rerank_mode,omitempty"`
}

func (r SearchRequest) Validate() error {
	if len(r.Query) > 4096 {
		return fmt.Errorf("query exceeds 4096 characters")
	}
	if len(r.Index) > 256 {
		return fmt.Errorf("index exceeds 256 characters")
	}
	if len(r.Tenant) > 256 {
		return fmt.Errorf("tenant exceeds 256 characters")
	}
	if len(r.RerankMode) > 64 {
		return fmt.Errorf("rerank_mode exceeds 64 characters")
	}
	return nil
}

type EvidenceCheck struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type Diagnostic struct {
	Kind             FailureKind     `json:"kind"`
	Label            string          `json:"label"`
	Stage            StageName       `json:"stage"`
	StageLabel       string          `json:"stage_label"`
	Summary          string          `json:"summary"`
	Checks           []EvidenceCheck `json:"checks"`
	SuggestedActions []string        `json:"suggested_actions"`
	AffectedStages   []StageName     `json:"affected_stages"`
	SuggestionSource string          `json:"suggestion_source"`
	GeneratedAt      time.Time       `json:"generated_at"`
}

type Failure struct {
	Kind       FailureKind `json:"kind"`
	Label      string      `json:"label"`
	Stage      StageName   `json:"stage"`
	Summary    string      `json:"summary"`
	Diagnostic Diagnostic  `json:"diagnostic"`
}

type StageRun struct {
	Stage      StageName   `json:"stage"`
	Label      string      `json:"label"`
	Status     StageStatus `json:"status"`
	DurationMS int64       `json:"duration_ms"`
	Detail     string      `json:"detail,omitempty"`
	Error      string      `json:"error,omitempty"`
	ReusedFrom string      `json:"reused_from,omitempty"`
	StartedAt  time.Time   `json:"started_at,omitempty"`
	FinishedAt time.Time   `json:"finished_at,omitempty"`
}

type RuntimeState struct {
	Query          string      `json:"query,omitempty"`
	Terms          []string    `json:"terms,omitempty"`
	Phrases        []string    `json:"phrases,omitempty"`
	IndexName      string      `json:"index_name,omitempty"`
	IndexTitle     string      `json:"index_title,omitempty"`
	IndexFound     bool        `json:"index_found,omitempty"`
	IndexStatus    string      `json:"index_status,omitempty"`
	AllowedTenants []string    `json:"allowed_tenants,omitempty"`
	RerankMode     string      `json:"rerank_mode,omitempty"`
	Documents      []Document  `json:"documents,omitempty"`
	Tenant         string      `json:"tenant,omitempty"`
	Authorized     bool        `json:"authorized,omitempty"`
	Matches        []Document  `json:"matches,omitempty"`
	Results        []RankedDoc `json:"results,omitempty"`
}

type Document struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Body  string   `json:"body"`
	Terms []string `json:"terms,omitempty"`
	Score int      `json:"score,omitempty"`
}

type RankedDoc struct {
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	Score   float64 `json:"score"`
	Rank    int     `json:"rank"`
	Snippet string  `json:"snippet,omitempty"`
}

type Attempt struct {
	ID                string        `json:"attempt_id"`
	Sequence          int           `json:"sequence"`
	Kind              string        `json:"kind"`
	CreatedAt         time.Time     `json:"created_at"`
	FinishedAt        time.Time     `json:"finished_at"`
	Request           SearchRequest `json:"request"`
	Outcome           Outcome       `json:"outcome"`
	Failure           *Failure      `json:"failure,omitempty"`
	Stages            []StageRun    `json:"stages"`
	State             *RuntimeState `json:"state,omitempty"`
	TimingSource      string        `json:"timing_source"`
	RerunStages       []StageName   `json:"rerun_stages,omitempty"`
	ReusedStages      []StageName   `json:"reused_stages,omitempty"`
	TotalStageMS      int64         `json:"total_stage_ms"`
	RerunStageMS      int64         `json:"rerun_stage_ms"`
	ReusedStageMS     int64         `json:"reused_stage_ms"`
	RepairOfAttemptID string        `json:"repair_of_attempt_id,omitempty"`
}

type Evidence struct {
	SchemaVersion   int            `json:"schema_version"`
	FaultID         string         `json:"fault_id"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
	Status          EvidenceStatus `json:"status"`
	OriginalRequest SearchRequest  `json:"original_request"`
	LatestRequest   SearchRequest  `json:"latest_request"`
	Attempts        []Attempt      `json:"attempts"`
}

func (e *Evidence) LatestAttempt() *Attempt {
	if len(e.Attempts) == 0 {
		return nil
	}
	return &e.Attempts[len(e.Attempts)-1]
}

func (e *Evidence) FirstFailure() *Attempt {
	for i := range e.Attempts {
		if e.Attempts[i].Failure != nil {
			return &e.Attempts[i]
		}
	}
	return nil
}

type AttemptSummary struct {
	AttemptID    string        `json:"attempt_id"`
	Sequence     int           `json:"sequence"`
	Kind         string        `json:"kind"`
	CreatedAt    time.Time     `json:"created_at"`
	Request      SearchRequest `json:"request"`
	Outcome      Outcome       `json:"outcome"`
	FailureKind  FailureKind   `json:"failure_kind,omitempty"`
	FailureLabel string        `json:"failure_label,omitempty"`
	FailureStage StageName     `json:"failure_stage,omitempty"`
	TotalStageMS int64         `json:"total_stage_ms"`
	TimingSource string        `json:"timing_source"`
	Stages       []StageTiming `json:"stages"`
}

type StageTiming struct {
	Stage      StageName   `json:"stage"`
	Label      string      `json:"label"`
	Status     StageStatus `json:"status"`
	DurationMS int64       `json:"duration_ms"`
	ReusedFrom string      `json:"reused_from,omitempty"`
}

type StageDelta struct {
	Stage        StageName   `json:"stage"`
	Label        string      `json:"label"`
	BeforeStatus StageStatus `json:"before_status"`
	AfterStatus  StageStatus `json:"after_status"`
	BeforeMS     int64       `json:"before_ms"`
	AfterMS      int64       `json:"after_ms"`
	DeltaMS      int64       `json:"delta_ms"`
	Rerun        bool        `json:"rerun"`
	Reused       bool        `json:"reused"`
}

type Comparison struct {
	SchemaVersion   int            `json:"schema_version"`
	ComparisonID    string         `json:"comparison_id"`
	FaultID         string         `json:"fault_id"`
	CreatedAt       time.Time      `json:"created_at"`
	RepairAttemptID string         `json:"repair_attempt_id"`
	Resolved        bool           `json:"resolved"`
	RerunStages     []StageName    `json:"rerun_stages"`
	ReusedStages    []StageName    `json:"reused_stages"`
	AppliedFix      SearchRequest  `json:"applied_fix"`
	Before          AttemptSummary `json:"before"`
	After           AttemptSummary `json:"after"`
	StageDeltas     []StageDelta   `json:"stage_deltas"`
}

type ComparisonBundle struct {
	SchemaVersion int          `json:"schema_version"`
	FaultID       string       `json:"fault_id"`
	Comparisons   []Comparison `json:"comparisons"`
}

func SummarizeAttempt(a *Attempt) AttemptSummary {
	summary := AttemptSummary{
		AttemptID:    a.ID,
		Sequence:     a.Sequence,
		Kind:         a.Kind,
		CreatedAt:    a.CreatedAt,
		Request:      a.Request,
		Outcome:      a.Outcome,
		TotalStageMS: a.TotalStageMS,
		TimingSource: a.TimingSource,
		Stages:       make([]StageTiming, 0, len(a.Stages)),
	}
	if a.Failure != nil {
		summary.FailureKind = a.Failure.Kind
		summary.FailureLabel = a.Failure.Label
		summary.FailureStage = a.Failure.Stage
	}
	for _, stage := range a.Stages {
		summary.Stages = append(summary.Stages, StageTiming{
			Stage:      stage.Stage,
			Label:      stage.Label,
			Status:     stage.Status,
			DurationMS: stage.DurationMS,
			ReusedFrom: stage.ReusedFrom,
		})
	}
	return summary
}

func BuildComparison(faultID string, before, after *Attempt) Comparison {
	comparison := Comparison{
		SchemaVersion:   SchemaVersion,
		FaultID:         faultID,
		CreatedAt:       time.Now().UTC(),
		RepairAttemptID: after.ID,
		Resolved:        after.Outcome == OutcomeSuccess,
		RerunStages:     copyStages(after.RerunStages),
		ReusedStages:    copyStages(after.ReusedStages),
		AppliedFix:      after.Request,
		Before:          SummarizeAttempt(before),
		After:           SummarizeAttempt(after),
	}
	beforeByStage := make(map[StageName]StageRun, len(before.Stages))
	for _, stage := range before.Stages {
		beforeByStage[stage.Stage] = stage
	}
	for _, stage := range after.Stages {
		previous, ok := beforeByStage[stage.Stage]
		if !ok {
			previous = StageRun{Stage: stage.Stage, Label: stage.Label, Status: StageStatusSkipped}
		}
		delta := StageDelta{
			Stage:        stage.Stage,
			Label:        stage.Label,
			BeforeStatus: previous.Status,
			AfterStatus:  stage.Status,
			BeforeMS:     previous.DurationMS,
			AfterMS:      stage.DurationMS,
			DeltaMS:      stage.DurationMS - previous.DurationMS,
			Rerun:        stage.Status == StageStatusOK || stage.Status == StageStatusFailed,
			Reused:       stage.Status == StageStatusReused,
		}
		comparison.StageDeltas = append(comparison.StageDeltas, delta)
	}
	return comparison
}

func copyStages(stages []StageName) []StageName {
	output := make([]StageName, 0, len(stages))
	return append(output, stages...)
}

func CloneState(in *RuntimeState) *RuntimeState {
	if in == nil {
		return &RuntimeState{}
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return &RuntimeState{}
	}
	var out RuntimeState
	if err := json.Unmarshal(raw, &out); err != nil {
		return &RuntimeState{}
	}
	return &out
}
