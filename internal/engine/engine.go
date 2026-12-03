package engine

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"searchfault/internal/faults"
	"searchfault/internal/idgen"
	"searchfault/internal/mockdata"
)

type Engine struct {
	config *mockdata.Config
	now    func() time.Time
	newID  func(string) string
}

func New(config *mockdata.Config) *Engine {
	return &Engine{
		config: config,
		now:    func() time.Time { return time.Now().UTC() },
		newID:  idgen.New,
	}
}

func (e *Engine) Search(request faults.SearchRequest) (faults.Attempt, error) {
	return e.run(request, nil, nil, "initial")
}

func (e *Engine) Repair(previous *faults.Attempt, overrides faults.SearchRequest) (faults.Attempt, error) {
	if previous == nil || previous.Failure == nil {
		return faults.Attempt{}, errors.New("previous attempt has no failure to repair")
	}
	rule, ok := e.config.RepairRule(previous.Failure.Kind)
	if !ok {
		return faults.Attempt{}, fmt.Errorf("no repair rule for %s", previous.Failure.Kind)
	}
	request := rule.AutoFix.Apply(previous.Request)
	request = applyOverrides(request, overrides)
	if err := request.Validate(); err != nil {
		return faults.Attempt{}, err
	}
	rerun := e.repairStages(previous, request)
	return e.run(request, previous, rerun, "repair")
}

func (e *Engine) RepairPreview(previous *faults.Attempt, overrides faults.SearchRequest) (faults.SearchRequest, []faults.StageName, error) {
	if previous == nil || previous.Failure == nil {
		return faults.SearchRequest{}, nil, errors.New("previous attempt has no failure to repair")
	}
	rule, ok := e.config.RepairRule(previous.Failure.Kind)
	if !ok {
		return faults.SearchRequest{}, nil, fmt.Errorf("no repair rule for %s", previous.Failure.Kind)
	}
	request := rule.AutoFix.Apply(previous.Request)
	request = applyOverrides(request, overrides)
	if err := request.Validate(); err != nil {
		return faults.SearchRequest{}, nil, err
	}
	return request, e.repairStages(previous, request), nil
}

func (e *Engine) run(request faults.SearchRequest, base *faults.Attempt, rerun []faults.StageName, kind string) (faults.Attempt, error) {
	request = e.withDefaults(request)
	if err := request.Validate(); err != nil {
		return faults.Attempt{}, err
	}
	now := e.now()
	attempt := faults.Attempt{
		ID:           e.newID("ATT"),
		Kind:         kind,
		CreatedAt:    now,
		Request:      request,
		Outcome:      faults.OutcomeSuccess,
		TimingSource: e.config.Sources.Timings,
		State:        faults.CloneState(nil),
	}
	if base != nil {
		attempt.Sequence = base.Sequence + 1
		attempt.State = faults.CloneState(base.State)
		attempt.RepairOfAttemptID = base.ID
	}
	if attempt.Sequence == 0 {
		attempt.Sequence = 1
	}
	rerunSet := make(map[faults.StageName]bool, len(rerun))
	if base == nil || len(rerun) == 0 {
		for _, stage := range faults.StageOrder {
			rerunSet[stage] = true
		}
	} else {
		for _, stage := range rerun {
			rerunSet[stage] = true
		}
	}
	prior := make(map[faults.StageName]faults.StageRun)
	if base != nil {
		for _, stage := range base.Stages {
			prior[stage.Stage] = stage
		}
	}

	for _, stage := range faults.StageOrder {
		if attempt.Failure != nil {
			attempt.Stages = append(attempt.Stages, skippedStage(stage, "上游阶段失败，未执行"))
			continue
		}
		if priorRun, ok := prior[stage]; ok && !rerunSet[stage] {
			if priorRun.Status == faults.StageStatusOK || priorRun.Status == faults.StageStatusReused {
				reused := priorRun
				reused.Status = faults.StageStatusReused
				if reused.ReusedFrom == "" {
					reused.ReusedFrom = base.ID
				}
				attempt.Stages = append(attempt.Stages, reused)
				attempt.ReusedStages = append(attempt.ReusedStages, stage)
				attempt.ReusedStageMS += reused.DurationMS
				attempt.TotalStageMS += reused.DurationMS
				continue
			}
		}
		started := e.now()
		detail, issue := e.executeStage(stage, &attempt)
		duration := e.config.Timing(stage)
		finished := e.now()
		run := faults.StageRun{
			Stage:      stage,
			Label:      stage.Label(),
			Status:     faults.StageStatusOK,
			DurationMS: duration,
			Detail:     detail,
			StartedAt:  started,
			FinishedAt: finished,
		}
		attempt.RerunStages = append(attempt.RerunStages, stage)
		attempt.RerunStageMS += duration
		attempt.TotalStageMS += duration
		if issue != nil {
			run.Status = faults.StageStatusFailed
			run.Error = issue.summary
			attempt.Outcome = faults.OutcomeFailure
			attempt.Failure = e.makeFailure(stage, issue)
		}
		attempt.Stages = append(attempt.Stages, run)
	}
	attempt.FinishedAt = e.now()
	return attempt, nil
}

func (e *Engine) withDefaults(request faults.SearchRequest) faults.SearchRequest {
	if request.Index == "" {
		request.Index = e.config.Indexes.DefaultIndex
	}
	if request.Tenant == "" {
		request.Tenant = e.config.Indexes.DefaultTenant
	}
	if request.RerankMode == "" {
		request.RerankMode = "auto"
	}
	return request
}

func applyOverrides(base, overrides faults.SearchRequest) faults.SearchRequest {
	if overrides.Query != "" {
		base.Query = overrides.Query
	}
	if overrides.Index != "" {
		base.Index = overrides.Index
	}
	if overrides.Tenant != "" {
		base.Tenant = overrides.Tenant
	}
	if overrides.RerankMode != "" {
		base.RerankMode = overrides.RerankMode
	}
	return base
}

func (e *Engine) repairStages(previous *faults.Attempt, request faults.SearchRequest) []faults.StageName {
	affected := make(map[faults.StageName]bool)
	rule, ok := e.config.RepairRule(previous.Failure.Kind)
	if ok {
		for _, stage := range rule.AffectedStages {
			affected[stage] = true
		}
	}
	affected[previous.Failure.Stage] = true
	if request.Query != previous.Request.Query {
		affected[faults.StageParse] = true
		affected[faults.StageRetrieve] = true
		affected[faults.StageRerank] = true
	}
	if request.Index != previous.Request.Index {
		affected[faults.StageIndexLookup] = true
		affected[faults.StageAuthorize] = true
		affected[faults.StageRetrieve] = true
		affected[faults.StageRerank] = true
	}
	if mockdata.NormalizeTenant(request.Tenant) != mockdata.NormalizeTenant(previous.Request.Tenant) {
		affected[faults.StageAuthorize] = true
		affected[faults.StageRetrieve] = true
		affected[faults.StageRerank] = true
	}
	if request.RerankMode != previous.Request.RerankMode {
		affected[faults.StageRerank] = true
	}
	rerun := make([]faults.StageName, 0, len(affected))
	for _, stage := range faults.StageOrder {
		if affected[stage] {
			rerun = append(rerun, stage)
		}
	}
	return rerun
}

func skippedStage(stage faults.StageName, detail string) faults.StageRun {
	return faults.StageRun{
		Stage:  stage,
		Label:  stage.Label(),
		Status: faults.StageStatusSkipped,
		Detail: detail,
	}
}

type stageIssue struct {
	kind    faults.FailureKind
	summary string
	checks  []faults.EvidenceCheck
}

func (e *Engine) makeFailure(stage faults.StageName, issue *stageIssue) *faults.Failure {
	rule, _ := e.config.RepairRule(issue.kind)
	label := issue.kind.Label()
	if rule.Label != "" {
		label = rule.Label
	}
	diagnostic := faults.Diagnostic{
		Kind:             issue.kind,
		Label:            label,
		Stage:            stage,
		StageLabel:       stage.Label(),
		Summary:          issue.summary,
		Checks:           issue.checks,
		SuggestedActions: append([]string(nil), rule.SuggestedActions...),
		AffectedStages:   append([]faults.StageName(nil), rule.AffectedStages...),
		SuggestionSource: e.config.Sources.Suggestions,
		GeneratedAt:      e.now(),
	}
	return &faults.Failure{
		Kind:       issue.kind,
		Label:      label,
		Stage:      stage,
		Summary:    issue.summary,
		Diagnostic: diagnostic,
	}
}

func check(name, value string) faults.EvidenceCheck {
	return faults.EvidenceCheck{Name: name, Value: value}
}

func joinQuoted(values []string) string {
	if len(values) == 0 {
		return "（无）"
	}
	quoted := make([]string, 0, len(values))
	for _, value := range values {
		quoted = append(quoted, fmt.Sprintf("%q", value))
	}
	return strings.Join(quoted, ", ")
}
