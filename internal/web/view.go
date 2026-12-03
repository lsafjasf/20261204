package web

import (
	"fmt"
	"strings"
	"time"

	"searchfault/internal/faults"
	"searchfault/internal/mockdata"
)

type homePage struct {
	Scenarios        []scenarioView
	IndexNames       []string
	TenantNames      []string
	DefaultIndex     string
	DefaultTenant    string
	Faults           []faultListItem
	ActiveCount      int
	RepairedCount    int
	TimingSource     string
	SuggestionSource string
}

type scenarioView struct {
	ID          string
	Title       string
	Description string
	Query       string
	Index       string
	Tenant      string
	RerankMode  string
}

type faultListItem struct {
	ID           string
	URL          string
	StatusLabel  string
	StatusClass  string
	KindLabel    string
	StageLabel   string
	UpdatedText  string
	AttemptCount int
}

type faultPage struct {
	FaultID         string
	Status          string
	StatusLabel     string
	StatusClass     string
	CreatedText     string
	UpdatedText     string
	EvidenceFile    string
	ComparisonFile  string
	EvidenceURL     string
	ComparisonURL   string
	FocusTitle      string
	FocusFailure    *failureView
	Latest          attemptView
	LatestIsSuccess bool
	Comparisons     []comparisonView
	History         []attemptView
	Repair          *repairView
}

type failureView struct {
	Kind             string
	Label            string
	Stage            string
	StageLabel       string
	Summary          string
	Checks           []checkView
	Actions          []string
	AffectedLabels   string
	SuggestionSource string
}

type checkView struct {
	Name  string
	Value string
}

type repairView struct {
	Query       string
	Index       string
	Tenant      string
	RerankMode  string
	RerunLabels string
	ActionCount int
}

type comparisonView struct {
	ID              string
	CreatedText     string
	ResolvedLabel   string
	ResolvedClass   string
	BeforeOutcome   string
	AfterOutcome    string
	BeforeFailure   string
	AfterFailure    string
	BeforeTotalMS   int64
	AfterTotalMS    int64
	DeltaTotalText  string
	RerunLabels     string
	ReusedLabels    string
	BeforeAttemptID string
	AfterAttemptID  string
	StageDeltas     []deltaView
}

type deltaView struct {
	Label             string
	BeforeStatusLabel string
	AfterStatusLabel  string
	BeforeMS          int64
	AfterMS           int64
	DeltaText         string
	Rerun             bool
	Reused            bool
}

type attemptView struct {
	ID             string
	Sequence       int
	KindLabel      string
	OutcomeLabel   string
	OutcomeClass   string
	CreatedText    string
	Query          string
	Index          string
	Tenant         string
	RerankMode     string
	FailureLabel   string
	FailureStage   string
	FailureSummary string
	RerunLabels    string
	ReusedLabels   string
	TotalStageMS   int64
	RerunStageMS   int64
	ReusedStageMS  int64
	TimingSource   string
	Stages         []stageView
	Results        []resultView
	ResultCount    int
}

type stageView struct {
	Label       string
	StatusLabel string
	StatusClass string
	DurationMS  int64
	Detail      string
	Error       string
	ReusedFrom  string
}

type resultView struct {
	Rank    int
	Title   string
	Snippet string
	Score   string
	ID      string
}

type searchSuccessPage struct {
	Attempt     attemptView
	ResultCount int
}

type errorPageData struct {
	Status  int
	Title   string
	Message string
}

func homePageData(config *mockdata.Config, evidence []*faults.Evidence, defaultIndex, defaultTenant string) homePage {
	page := homePage{
		IndexNames:       config.Indexes.Names(),
		TenantNames:      config.AllTenants(),
		DefaultIndex:     defaultIndex,
		DefaultTenant:    defaultTenant,
		TimingSource:     config.Sources.Timings,
		SuggestionSource: config.Sources.Suggestions,
	}
	for _, scenario := range config.Scenarios {
		page.Scenarios = append(page.Scenarios, scenarioView{
			ID:          scenario.ID,
			Title:       scenario.Title,
			Description: scenario.Description,
			Query:       scenario.Request.Query,
			Index:       scenario.Request.Index,
			Tenant:      scenario.Request.Tenant,
			RerankMode:  scenario.Request.RerankMode,
		})
	}
	for _, item := range evidence {
		view := faultListItem{
			ID:           item.FaultID,
			URL:          "/faults/" + item.FaultID,
			StatusLabel:  evidenceStatusLabel(item.Status),
			StatusClass:  evidenceStatusClass(item.Status),
			UpdatedText:  formatTime(item.UpdatedAt),
			AttemptCount: len(item.Attempts),
		}
		if failure := item.FirstFailure(); failure != nil && failure.Failure != nil {
			view.KindLabel = failure.Failure.Label
			view.StageLabel = failure.Failure.Stage.Label()
		}
		page.Faults = append(page.Faults, view)
		if item.Status == faults.EvidenceRepaired {
			page.RepairedCount++
		} else {
			page.ActiveCount++
		}
	}
	return page
}

func (s *Server) faultPageData(evidence *faults.Evidence, bundle faults.ComparisonBundle) (faultPage, error) {
	faultPath, _ := s.store.FaultPath(evidence.FaultID)
	comparisonPath, _ := s.store.ComparisonPath(evidence.FaultID)
	latest := evidence.LatestAttempt()
	if latest == nil {
		return faultPage{}, fmt.Errorf("fault %s has no attempts", evidence.FaultID)
	}
	focus := evidence.FirstFailure()
	title := "原始失败诊断"
	if latest.Failure != nil {
		focus = latest
		title = "当前失败诊断"
	}
	page := faultPage{
		FaultID:         evidence.FaultID,
		Status:          string(evidence.Status),
		StatusLabel:     evidenceStatusLabel(evidence.Status),
		StatusClass:     evidenceStatusClass(evidence.Status),
		CreatedText:     formatTime(evidence.CreatedAt),
		UpdatedText:     formatTime(evidence.UpdatedAt),
		EvidenceFile:    faultPath,
		ComparisonFile:  comparisonPath,
		EvidenceURL:     "/api/faults/" + evidence.FaultID,
		ComparisonURL:   "/api/faults/" + evidence.FaultID + "/comparisons",
		FocusTitle:      title,
		Latest:          attemptViewOf(*latest),
		LatestIsSuccess: latest.Outcome == faults.OutcomeSuccess,
	}
	if focus != nil && focus.Failure != nil {
		failure := failureViewOf(focus.Failure)
		page.FocusFailure = &failure
	}
	for index := len(evidence.Attempts) - 1; index >= 0; index-- {
		page.History = append(page.History, attemptViewOf(evidence.Attempts[index]))
	}
	for _, comparison := range bundle.Comparisons {
		page.Comparisons = append(page.Comparisons, comparisonViewOf(comparison))
	}
	if latest.Failure != nil {
		preview, rerun, err := s.engine.RepairPreview(latest, faults.SearchRequest{})
		if err != nil {
			return faultPage{}, err
		}
		page.Repair = &repairView{
			Query:       preview.Query,
			Index:       preview.Index,
			Tenant:      preview.Tenant,
			RerankMode:  preview.RerankMode,
			RerunLabels: stageLabels(rerun),
			ActionCount: len(latest.Failure.Diagnostic.SuggestedActions),
		}
	}
	return page, nil
}

func searchSuccessPageData(attempt faults.Attempt) searchSuccessPage {
	view := attemptViewOf(attempt)
	return searchSuccessPage{
		Attempt:     view,
		ResultCount: len(view.Results),
	}
}

func failureViewOf(failure *faults.Failure) failureView {
	view := failureView{
		Kind:             string(failure.Kind),
		Label:            failure.Label,
		Stage:            string(failure.Stage),
		StageLabel:       failure.Stage.Label(),
		Summary:          failure.Summary,
		Actions:          append([]string(nil), failure.Diagnostic.SuggestedActions...),
		AffectedLabels:   stageLabels(failure.Diagnostic.AffectedStages),
		SuggestionSource: failure.Diagnostic.SuggestionSource,
	}
	for _, check := range failure.Diagnostic.Checks {
		view.Checks = append(view.Checks, checkView{Name: check.Name, Value: check.Value})
	}
	return view
}

func attemptViewOf(attempt faults.Attempt) attemptView {
	view := attemptView{
		ID:            attempt.ID,
		Sequence:      attempt.Sequence,
		KindLabel:     attemptKindLabel(attempt.Kind),
		OutcomeLabel:  outcomeLabel(attempt.Outcome),
		OutcomeClass:  outcomeClass(attempt.Outcome),
		CreatedText:   formatTime(attempt.CreatedAt),
		Query:         attempt.Request.Query,
		Index:         attempt.Request.Index,
		Tenant:        attempt.Request.Tenant,
		RerankMode:    attempt.Request.RerankMode,
		RerunLabels:   stageLabels(attempt.RerunStages),
		ReusedLabels:  stageLabels(attempt.ReusedStages),
		TotalStageMS:  attempt.TotalStageMS,
		RerunStageMS:  attempt.RerunStageMS,
		ReusedStageMS: attempt.ReusedStageMS,
		TimingSource:  attempt.TimingSource,
	}
	if attempt.Failure != nil {
		view.FailureLabel = attempt.Failure.Label
		view.FailureStage = attempt.Failure.Stage.Label()
		view.FailureSummary = attempt.Failure.Summary
	}
	for _, stage := range attempt.Stages {
		view.Stages = append(view.Stages, stageView{
			Label:       stage.Label,
			StatusLabel: stageStatusLabel(stage.Status),
			StatusClass: stageStatusClass(stage.Status),
			DurationMS:  stage.DurationMS,
			Detail:      stage.Detail,
			Error:       stage.Error,
			ReusedFrom:  stage.ReusedFrom,
		})
	}
	if attempt.State != nil {
		for _, result := range attempt.State.Results {
			view.Results = append(view.Results, resultView{
				Rank:    result.Rank,
				Title:   result.Title,
				Snippet: result.Snippet,
				Score:   fmt.Sprintf("%.0f", result.Score),
				ID:      result.ID,
			})
		}
	}
	view.ResultCount = len(view.Results)
	return view
}

func comparisonViewOf(comparison faults.Comparison) comparisonView {
	view := comparisonView{
		ID:              comparison.ComparisonID,
		CreatedText:     formatTime(comparison.CreatedAt),
		ResolvedLabel:   resolvedLabel(comparison.Resolved),
		ResolvedClass:   resolvedClass(comparison.Resolved),
		BeforeOutcome:   outcomeLabel(comparison.Before.Outcome),
		AfterOutcome:    outcomeLabel(comparison.After.Outcome),
		BeforeFailure:   summaryFailure(comparison.Before),
		AfterFailure:    summaryFailure(comparison.After),
		BeforeTotalMS:   comparison.Before.TotalStageMS,
		AfterTotalMS:    comparison.After.TotalStageMS,
		DeltaTotalText:  signedMS(comparison.After.TotalStageMS - comparison.Before.TotalStageMS),
		RerunLabels:     stageLabels(comparison.RerunStages),
		ReusedLabels:    stageLabels(comparison.ReusedStages),
		BeforeAttemptID: comparison.Before.AttemptID,
		AfterAttemptID:  comparison.After.AttemptID,
	}
	for _, delta := range comparison.StageDeltas {
		view.StageDeltas = append(view.StageDeltas, deltaView{
			Label:             delta.Label,
			BeforeStatusLabel: stageStatusLabel(delta.BeforeStatus),
			AfterStatusLabel:  stageStatusLabel(delta.AfterStatus),
			BeforeMS:          delta.BeforeMS,
			AfterMS:           delta.AfterMS,
			DeltaText:         signedMS(delta.DeltaMS),
			Rerun:             delta.Rerun,
			Reused:            delta.Reused,
		})
	}
	return view
}

func summaryFailure(summary faults.AttemptSummary) string {
	if summary.FailureLabel == "" {
		return "无"
	}
	return summary.FailureLabel + " / " + summary.FailureStage.Label()
}

func evidenceStatusLabel(status faults.EvidenceStatus) string {
	switch status {
	case faults.EvidenceOpen:
		return "待修复"
	case faults.EvidenceRepaired:
		return "已修复"
	case faults.EvidenceRepairFailed:
		return "修复失败"
	default:
		return string(status)
	}
}

func evidenceStatusClass(status faults.EvidenceStatus) string {
	switch status {
	case faults.EvidenceOpen:
		return "warn"
	case faults.EvidenceRepaired:
		return "good"
	default:
		return "bad"
	}
}

func stageStatusLabel(status faults.StageStatus) string {
	switch status {
	case faults.StageStatusOK:
		return "已执行"
	case faults.StageStatusFailed:
		return "失败"
	case faults.StageStatusReused:
		return "已复用"
	case faults.StageStatusSkipped:
		return "未执行"
	default:
		return string(status)
	}
}

func stageStatusClass(status faults.StageStatus) string {
	switch status {
	case faults.StageStatusOK:
		return "good"
	case faults.StageStatusFailed:
		return "bad"
	case faults.StageStatusReused:
		return "reused"
	default:
		return "muted"
	}
}

func outcomeLabel(outcome faults.Outcome) string {
	if outcome == faults.OutcomeSuccess {
		return "成功"
	}
	return "失败"
}

func outcomeClass(outcome faults.Outcome) string {
	if outcome == faults.OutcomeSuccess {
		return "good"
	}
	return "bad"
}

func attemptKindLabel(kind string) string {
	if kind == "repair" {
		return "修复重跑"
	}
	return "首次检索"
}

func resolvedLabel(resolved bool) string {
	if resolved {
		return "已解决"
	}
	return "未解决"
}

func resolvedClass(resolved bool) string {
	if resolved {
		return "good"
	}
	return "bad"
}

func stageLabels(stages []faults.StageName) string {
	if len(stages) == 0 {
		return "无"
	}
	labels := make([]string, 0, len(stages))
	for _, stage := range stages {
		labels = append(labels, stage.Label())
	}
	return strings.Join(labels, " → ")
}

func signedMS(value int64) string {
	if value > 0 {
		return fmt.Sprintf("+%d ms", value)
	}
	return fmt.Sprintf("%d ms", value)
}

func formatTime(value time.Time) string {
	return value.Format("2006-01-02 15:04:05 UTC")
}
