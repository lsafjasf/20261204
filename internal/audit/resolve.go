package audit

import (
	"fmt"
	"strings"
	"time"

	"github.com/lsafjasf/20261204/licenseaudit/internal/license"
	"github.com/lsafjasf/20261204/licenseaudit/internal/model"
	"github.com/lsafjasf/20261204/licenseaudit/internal/store"
)

// Resolution actions.
const (
	ActionReplace      = "replace"
	ActionMarkUnusable = "mark_unusable"
	ActionClose        = "close"
)

// ResolveResult summarizes one manual resolution.
type ResolveResult struct {
	Record model.ConflictRecord `json:"record"`
}

// ResolveAllResult summarizes the batch auto-resolution.
type ResolveAllResult struct {
	Processed []string `json:"processed"`
	Replaced  []string `json:"replaced"`
	Blocked   []string `json:"blocked"`
	Closed    []string `json:"closed"`
}

// Resolve applies a manual decision to one conflict record.
func (s *Service) Resolve(conflictID, action, candidateID, reason, actor string) (*model.ConflictRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(actor) == "" {
		actor = "http:resolve"
	}
	ledger, err := s.st.LoadConflicts()
	if err != nil {
		return nil, err
	}
	reg, err := s.st.LoadRegistry()
	if err != nil {
		return nil, err
	}
	idx := findConflictIndex(ledger, conflictID)
	if idx < 0 {
		return nil, fmt.Errorf("%w: 冲突记录 %s", store.ErrNotFound, conflictID)
	}
	now := s.clock()
	if err := applyDecision(ledger, reg, idx, action, candidateID, reason, actor, now); err != nil {
		return nil, err
	}
	ledger.UpdatedAt = now
	if err := s.st.SaveRegistry(reg); err != nil {
		return nil, fmt.Errorf("保存引用解析结果: %w", err)
	}
	if err := s.st.SaveConflicts(ledger); err != nil {
		return nil, fmt.Errorf("保存冲突台账: %w", err)
	}
	out := ledger.Conflicts[idx]
	return &out, nil
}

// ResolveAll deterministically processes every open conflict: apply the
// highest-scoring eligible mock candidate when one exists; otherwise mark
// the source unusable with the recorded explicit reason.
func (s *Service) ResolveAll(actor string) (*ResolveAllResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(actor) == "" {
		actor = "system:auto-resolve"
	}
	ledger, err := s.st.LoadConflicts()
	if err != nil {
		return nil, err
	}
	reg, err := s.st.LoadRegistry()
	if err != nil {
		return nil, err
	}
	result := &ResolveAllResult{
		Processed: []string{}, Replaced: []string{}, Blocked: []string{}, Closed: []string{},
	}
	now := s.clock()

	for i := range ledger.Conflicts {
		rec := &ledger.Conflicts[i]
		if rec.Status != model.ConflictOpen {
			continue
		}
		result.Processed = append(result.Processed, rec.ID)
		best := eligibleCandidates(rec)
		if len(best) > 0 {
			if err := applyDecision(ledger, reg, i, ActionReplace, best[0].SourceID, best[0].Reason, actor, now); err != nil {
				return nil, err
			}
			result.Replaced = append(result.Replaced, rec.ID)
			continue
		}
		reason := rec.NoReplacementReason
		if strings.TrimSpace(reason) == "" {
			reason = buildNoReplacementReason(rec)
		}
		if err := applyDecision(ledger, reg, i, ActionMarkUnusable, "", reason, actor, now); err != nil {
			return nil, err
		}
		result.Blocked = append(result.Blocked, rec.ID)
	}

	ledger.UpdatedAt = now
	if err := s.st.SaveRegistry(reg); err != nil {
		return nil, fmt.Errorf("保存引用解析结果: %w", err)
	}
	if err := s.st.SaveConflicts(ledger); err != nil {
		return nil, fmt.Errorf("保存冲突台账: %w", err)
	}
	return result, nil
}

func findConflictIndex(ledger *model.ConflictLedger, id string) int {
	for i := range ledger.Conflicts {
		if ledger.Conflicts[i].ID == id {
			return i
		}
	}
	return -1
}

// applyDecision mutates the ledger record and the matching registry citation
// and appends a history snapshot. It performs no persistence.
func applyDecision(
	ledger *model.ConflictLedger,
	reg *model.Registry,
	idx int,
	action, candidateID, reason, actor string,
	now time.Time,
) error {
	rec := &ledger.Conflicts[idx]
	fromStatus := rec.Status
	fromProc := rec.ProcessingStatus

	switch action {
	case ActionReplace:
		candIdx := -1
		for i := range rec.Candidates {
			if rec.Candidates[i].SourceID == candidateID {
				candIdx = i
				break
			}
		}
		if candIdx < 0 {
			return fmt.Errorf("%w: 冲突 %s 没有候选来源 %s", store.ErrValidation, rec.ID, candidateID)
		}
		cand := &rec.Candidates[candIdx]
		usage := model.CitationRequest{
			ID: rec.CitationID, Region: rec.Region, IntendedUses: rec.IntendedUses,
		}
		ev := license.Evaluate(usage, cand.License, rec.AuditAt)
		if len(ev.Violations) > 0 {
			msgs := make([]string, 0, len(ev.Violations))
			for _, v := range ev.Violations {
				msgs = append(msgs, v.Message)
			}
			return fmt.Errorf("%w: 候选 %s 未通过许可复核：%s", store.ErrValidation, cand.SourceID, strings.Join(msgs, "；"))
		}
		if strings.TrimSpace(reason) == "" {
			reason = cand.Reason
		}
		rec.Decision = &model.Decision{
			Action: ActionReplace, CandidateID: cand.SourceID, EffectiveSourceID: cand.SourceID,
			Reason: reason, DecidedBy: actor, DecidedAt: now,
		}
		rec.Status = model.ConflictResolved
		rec.ProcessingStatus = model.ProcReplaced
		appendConflictHistory(rec, now, actor, "conflict.replace",
			fmt.Sprintf("采用可替换来源 %s（%s）", cand.SourceID, cand.Title),
			fromStatus, model.ConflictResolved, fromProc, model.ProcReplaced)
		applyCitationResolution(reg, rec.CitationID, cand.SourceID, reason, now)

	case ActionMarkUnusable:
		if strings.TrimSpace(reason) == "" {
			return fmt.Errorf("%w: 判定不可使用时必须提供明确原因", store.ErrValidation)
		}
		rec.Decision = &model.Decision{
			Action: ActionMarkUnusable, Reason: reason, DecidedBy: actor, DecidedAt: now,
		}
		rec.Status = model.ConflictBlocked
		rec.ProcessingStatus = model.ProcUnusable
		appendConflictHistory(rec, now, actor, "conflict.mark_unusable",
			"判定该来源不可使用："+reason,
			fromStatus, model.ConflictBlocked, fromProc, model.ProcUnusable)
		applyCitationResolution(reg, rec.CitationID, "", "不可使用："+reason, now)

	case ActionClose:
		rec.Decision = &model.Decision{
			Action: ActionClose, Reason: reason, DecidedBy: actor, DecidedAt: now,
		}
		rec.Status = model.ConflictClosed
		rec.ProcessingStatus = model.ProcClosed
		note := "人工归档关闭该冲突"
		if reason != "" {
			note += "：" + reason
		}
		appendConflictHistory(rec, now, actor, "conflict.close", note,
			fromStatus, model.ConflictClosed, fromProc, model.ProcClosed)

	default:
		return fmt.Errorf("%w: 未知处理动作 %q（支持 replace/mark_unusable/close）", store.ErrValidation, action)
	}
	return nil
}

func applyCitationResolution(reg *model.Registry, citationID, replacementID, note string, at time.Time) {
	for i := range reg.Citations {
		if reg.Citations[i].ID != citationID {
			continue
		}
		reg.Citations[i].ReplacementSourceID = replacementID
		reg.Citations[i].ResolutionNote = note
		resolvedAt := at
		reg.Citations[i].ResolvedAt = &resolvedAt
		return
	}
}
