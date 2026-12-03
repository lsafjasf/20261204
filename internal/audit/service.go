// Package audit orchestrates the license audit workflow: load the registry,
// read license pages through the mock HTTP interface, evaluate use/region/
// validity with the standard-library engine, ask the local mock for
// replacement suggestions, and persist conflict ledgers with status,
// processing state and append-only history snapshots.
package audit

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lsafjasf/20261204/licenseaudit/internal/license"
	"github.com/lsafjasf/20261204/licenseaudit/internal/model"
	"github.com/lsafjasf/20261204/licenseaudit/internal/store"
)

// LicensePageReader is the interface for reading license pages over HTTP.
type LicensePageReader interface {
	FetchLicensePage(ctx context.Context, sourceID string) (model.LicensePage, error)
}

// ReplacementSuggester is the interface for mock replacement suggestions.
type ReplacementSuggester interface {
	SuggestReplacements(ctx context.Context, req model.SuggestRequest) (model.SuggestResponse, error)
}

// RunOptions parameterizes one audit run.
type RunOptions struct {
	At      time.Time // zero means current UTC time
	Actor   string
	MockURL string
}

// Service is the audit application service.
type Service struct {
	st    *store.Store
	pages LicensePageReader
	sugg  ReplacementSuggester
	clock func() time.Time

	mu   sync.Mutex
	last *model.AuditReport
}

// New creates an audit service. pages/sugg may be nil for resolution-only
// callers; Run requires both.
func New(st *store.Store, pages LicensePageReader, sugg ReplacementSuggester) *Service {
	return &Service{
		st:    st,
		pages: pages,
		sugg:  sugg,
		clock: func() time.Time { return time.Now().UTC() },
	}
}

// SetClock overrides the time source (mainly for deterministic tests).
func (s *Service) SetClock(fn func() time.Time) { s.clock = fn }

// Store exposes the underlying JSON store.
func (s *Service) Store() *store.Store { return s.st }

// LastReport returns the most recent in-process audit report, if any.
func (s *Service) LastReport() *model.AuditReport {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last == nil {
		return nil
	}
	cp := *s.last
	return &cp
}

// FetchLicensePage delegates a license-page read to the configured interface.
func (s *Service) FetchLicensePage(ctx context.Context, sourceID string) (model.LicensePage, error) {
	if s.pages == nil {
		return model.LicensePage{}, fmt.Errorf("许可证页接口未配置")
	}
	return s.pages.FetchLicensePage(ctx, sourceID)
}

// ListConflicts returns the persisted conflict ledger.
func (s *Service) ListConflicts() (*model.ConflictLedger, error) {
	return s.st.LoadConflicts()
}

// ListExports returns the persisted export ledger.
func (s *Service) ListExports() (*model.ExportLedger, error) {
	return s.st.LoadExports()
}

// Run executes a full audit and persists the conflict ledger + report file.
func (s *Service) Run(ctx context.Context, opts RunOptions) (*model.AuditReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.clock()
	auditAt := opts.At.UTC()
	if auditAt.IsZero() {
		auditAt = now
	}
	actor := opts.Actor
	if strings.TrimSpace(actor) == "" {
		actor = "system:audit"
	}

	reg, err := s.st.LoadRegistry()
	if err != nil {
		return nil, err
	}
	ledger, err := s.st.LoadConflicts()
	if err != nil {
		return nil, err
	}

	citations := append([]model.CitationRequest(nil), reg.Citations...)
	sort.Slice(citations, func(i, j int) bool { return citations[i].ID < citations[j].ID })

	report := &model.AuditReport{
		RunID:       newRunID(auditAt),
		GeneratedAt: now,
		AuditAt:     auditAt,
		Root:        s.st.Root,
		MockURL:     opts.MockURL,
		Findings:    []model.Finding{},
		Conflicts:   []model.ConflictRecord{},
		Summary:     model.AuditSummary{ByKind: map[string]int{}},
	}

	for _, cit := range citations {
		src, ok := reg.Source(cit.SourceID)
		if !ok {
			return nil, fmt.Errorf("引用 %s 指向未知来源 %s", cit.ID, cit.SourceID)
		}
		finding := model.Finding{
			Citation: cit, Source: src, EvaluatedAt: s.clock(),
			Warnings: []string{},
		}

		page, pageErr := s.fetchPage(ctx, src.ID)
		if pageErr != nil {
			finding.Warnings = append(finding.Warnings, "许可证页通过接口读取失败："+pageErr.Error())
		} else {
			finding.LicensePage = &page
		}

		ev := license.Evaluate(cit, src.License, auditAt)
		finding.Violations = ev.Violations
		finding.Warnings = append(finding.Warnings, ev.Warnings...)

		if ev.Compliant {
			finding.Verdict = "compliant"
			report.Summary.Compliant++
		} else {
			finding.Verdict = "conflict"
			report.Summary.Conflict++
			for _, v := range ev.Violations {
				report.Summary.ByKind[string(v.Kind)]++
			}
			rec, err := s.upsertConflict(ctx, ledger, cit, src, auditAt, finding.LicensePage, ev.Violations, actor)
			if err != nil {
				return nil, err
			}
			finding.ConflictID = rec.ID
			report.Conflicts = append(report.Conflicts, *rec)
		}
		report.Findings = append(report.Findings, finding)
	}

	report.Summary.Total = len(citations)
	summarizeLedger(ledger, &report.Summary)
	ledger.UpdatedAt = s.clock()
	if err := s.st.SaveConflicts(ledger); err != nil {
		return nil, fmt.Errorf("保存冲突台账: %w", err)
	}
	if err := s.st.WriteReport(report); err != nil {
		return nil, fmt.Errorf("保存审计报告: %w", err)
	}
	s.last = report
	return report, nil
}

func (s *Service) fetchPage(ctx context.Context, sourceID string) (model.LicensePage, error) {
	if s.pages == nil {
		return model.LicensePage{}, fmt.Errorf("mock 许可证页接口未配置")
	}
	return s.pages.FetchLicensePage(ctx, sourceID)
}

func (s *Service) upsertConflict(
	ctx context.Context,
	ledger *model.ConflictLedger,
	cit model.CitationRequest,
	src model.Source,
	auditAt time.Time,
	page *model.LicensePage,
	violations []model.Violation,
	actor string,
) (*model.ConflictRecord, error) {
	for i := range ledger.Conflicts {
		if ledger.Conflicts[i].CitationID == cit.ID {
			return &ledger.Conflicts[i], nil
		}
	}

	now := s.clock()
	rec := model.ConflictRecord{
		ID:               nextID("CF-", conflictIDs(ledger.Conflicts)),
		CitationID:       cit.ID,
		KnowledgeID:      cit.KnowledgeID,
		CitationTitle:    cit.Title,
		SourceID:         src.ID,
		SourceTitle:      src.Title,
		AuditAt:          auditAt,
		Region:           model.NormalizeRegion(cit.Region),
		IntendedUses:     append([]model.Use(nil), cit.IntendedUses...),
		Violations:       append([]model.Violation(nil), violations...),
		LicensePage:      page,
		Candidates:       []model.Candidate{},
		Status:           model.ConflictOpen,
		ProcessingStatus: model.ProcPending,
		CreatedAt:        now,
		UpdatedAt:        now,
		History:          []model.ConflictHistoryEntry{},
	}
	appendConflictHistory(&rec, now, actor, "audit.detected",
		"审计检出许可冲突："+violationSummary(violations),
		"", model.ConflictOpen, "", model.ProcPending)

	s.enrichSuggestions(ctx, &rec, cit, auditAt, actor)

	ledger.Conflicts = append(ledger.Conflicts, rec)
	return &ledger.Conflicts[len(ledger.Conflicts)-1], nil
}

func (s *Service) enrichSuggestions(
	ctx context.Context,
	rec *model.ConflictRecord,
	cit model.CitationRequest,
	auditAt time.Time,
	actor string,
) {
	now := s.clock()
	if s.sugg == nil {
		rec.MockError = "未配置本地 mock 替换建议接口"
		rec.NoReplacementReason = "替换来源建议接口未配置，无法获取可替换来源。"
		rec.ProcessingStatus = model.ProcMockSuggested
		appendConflictHistory(rec, now, actor, "mock.suggest.failed", rec.MockError,
			model.ConflictOpen, model.ConflictOpen, model.ProcPending, model.ProcMockSuggested)
		return
	}
	resp, err := s.sugg.SuggestReplacements(ctx, model.SuggestRequest{
		CitationID: cit.ID,
		SourceID:   rec.SourceID,
		Title:      rec.CitationTitle,
		Uses:       cit.IntendedUses,
		Region:     cit.Region,
		AuditAt:    auditAt,
		Violations: rec.Violations,
	})
	if err != nil {
		rec.MockError = err.Error()
		rec.NoReplacementReason = "本地 mock 替换建议接口调用失败：" + err.Error()
		rec.ProcessingStatus = model.ProcMockSuggested
		appendConflictHistory(rec, now, actor, "mock.suggest.failed", err.Error(),
			model.ConflictOpen, model.ConflictOpen, model.ProcPending, model.ProcMockSuggested)
		return
	}

	rec.MockVersion = resp.MockVersion
	suggestedAt := s.clock()
	rec.MockSuggestedAt = &suggestedAt
	rec.NoReplacementReason = resp.NoReplacementReason
	for _, rep := range resp.Suggestions {
		ev := license.EvaluateReplacement(cit, rep.License, auditAt)
		rec.Candidates = append(rec.Candidates, model.Candidate{
			SourceID:    rep.SourceID,
			Title:       rep.Title,
			Publisher:   rep.Publisher,
			Reason:      rep.Reason,
			Score:       rep.Score,
			License:     rep.License,
			PageURL:     rep.PageURL,
			Eligible:    len(ev.Violations) == 0,
			Checks:      ev.Violations,
			EvaluatedAt: suggestedAt,
		})
	}
	if rec.NoReplacementReason == "" && countEligible(rec) == 0 {
		rec.NoReplacementReason = buildNoReplacementReason(rec)
	}
	rec.ProcessingStatus = model.ProcMockSuggested
	note := fmt.Sprintf("本地 mock（%s）返回 %d 个候选，%d 个通过许可复核",
		resp.MockVersion, len(rec.Candidates), countEligible(rec))
	if rec.NoReplacementReason != "" {
		note += "；已记录明确不可使用原因"
	}
	appendConflictHistory(rec, suggestedAt, actor, "mock.suggested", note,
		model.ConflictOpen, model.ConflictOpen, model.ProcPending, model.ProcMockSuggested)
}

func summarizeLedger(ledger *model.ConflictLedger, summary *model.AuditSummary) {
	summary.Open = 0
	summary.Resolved = 0
	summary.Blocked = 0
	summary.Closed = 0
	summary.ReplacementReady = 0
	for _, rec := range ledger.Conflicts {
		switch rec.Status {
		case model.ConflictOpen:
			summary.Open++
		case model.ConflictResolved:
			summary.Resolved++
		case model.ConflictBlocked:
			summary.Blocked++
		case model.ConflictClosed:
			summary.Closed++
		}
		if rec.Status == model.ConflictOpen && countEligible(&rec) > 0 {
			summary.ReplacementReady++
		}
	}
}

func countEligible(rec *model.ConflictRecord) int {
	n := 0
	for _, c := range rec.Candidates {
		if c.Eligible {
			n++
		}
	}
	return n
}

func eligibleCandidates(rec *model.ConflictRecord) []model.Candidate {
	out := make([]model.Candidate, 0)
	for _, c := range rec.Candidates {
		if c.Eligible {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].SourceID < out[j].SourceID
	})
	return out
}

func buildNoReplacementReason(rec *model.ConflictRecord) string {
	if len(rec.Candidates) == 0 {
		return fmt.Sprintf("来源 %s 的许可冲突（%s）无法在当前用途 [%s]、地区 %s、审计时点下消除，且本地 mock 替代目录未返回可替换来源。",
			rec.SourceID, violationSummary(rec.Violations), model.UseLabels(rec.IntendedUses), rec.Region)
	}
	parts := make([]string, 0, len(rec.Candidates))
	for _, c := range rec.Candidates {
		if c.Eligible {
			continue
		}
		checks := make([]string, 0, len(c.Checks))
		for _, v := range c.Checks {
			checks = append(checks, v.Message)
		}
		parts = append(parts, fmt.Sprintf("候选 %s 未通过复核：%s", c.SourceID, strings.Join(checks, "；")))
	}
	return "mock 返回的候选来源均不满足引用要求：" + strings.Join(parts, " | ")
}

func violationSummary(vs []model.Violation) string {
	parts := make([]string, 0, len(vs))
	for _, v := range vs {
		parts = append(parts, model.ViolationLabel(v.Kind))
	}
	return strings.Join(parts, "、")
}

func appendConflictHistory(
	rec *model.ConflictRecord,
	at time.Time,
	actor, action, note string,
	fromStatus, toStatus model.ConflictStatus,
	fromProc, toProc model.ProcessingStatus,
) {
	rec.UpdatedAt = at
	rec.History = append(rec.History, model.ConflictHistoryEntry{
		Seq:            len(rec.History) + 1,
		At:             at,
		Actor:          actor,
		Action:         action,
		Note:           note,
		FromStatus:     fromStatus,
		ToStatus:       toStatus,
		FromProcessing: fromProc,
		ToProcessing:   toProc,
		Snapshot:       rec.Snapshot(),
	})
}

func conflictIDs(records []model.ConflictRecord) []string {
	ids := make([]string, 0, len(records))
	for _, r := range records {
		ids = append(ids, r.ID)
	}
	return ids
}

func nextID(prefix string, existing []string) string {
	max := 0
	for _, id := range existing {
		var n int
		if _, err := fmt.Sscanf(strings.TrimPrefix(id, prefix), "%d", &n); err == nil && n > max {
			max = n
		}
	}
	return fmt.Sprintf("%s%04d", prefix, max+1)
}

func newRunID(at time.Time) string {
	b := make([]byte, 2)
	_, _ = rand.Read(b)
	return "RUN-" + at.Format("20060102-150405") + "-" + hex.EncodeToString(b)
}
