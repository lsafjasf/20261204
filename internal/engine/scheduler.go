package engine

import (
	"context"
	"fmt"
	"slices"

	"github.com/lsafjasf/20261204/retrieval/internal/mock"
	"github.com/lsafjasf/20261204/retrieval/internal/model"
)

const SubStatusUnknown model.SubStatus = "unknown"

func ensureItems(items []model.EvidenceItem) []model.EvidenceItem {
	if items == nil {
		return []model.EvidenceItem{}
	}
	return items
}

// ExecuteRun walks the DAG in topological order. A node only runs when all
// prerequisites have evidence; otherwise it is marked blocked and every
// downstream hop is stopped with an explicit gap description. Nodes that
// already hold a result (e.g. unchanged branches after a partial rerun) are
// skipped rather than recalled again.
func (e *Engine) ExecuteRun(ctx context.Context, runID string) (*model.Run, error) {
	run, err := e.store.Get(runID)
	if err != nil {
		return nil, err
	}
	order, err := e.validate(run)
	if err != nil {
		return nil, err
	}

	for _, id := range order {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		sub := run.Subs[id]

		// De-duplication: never re-invoke the mock for a resolved node.
		if sub.Status == model.StatusDone && run.Results[id] != nil {
			continue
		}

		blockedBy, gap := e.prerequisiteGap(run, sub)
		if gap {
			e.markBlocked(run, sub, blockedBy)
			continue
		}

		// Same-fingerprint de-duplication across structurally identical nodes.
		if alias := e.findResolvedAlias(run, sub); alias != "" {
			e.reuseAlias(run, sub, alias)
			if err := e.store.Save(run); err != nil {
				return nil, err
			}
			continue
		}

		if err := e.runNode(ctx, run, sub); err != nil {
			return nil, err
		}
	}

	e.syncGaps(run)
	run.UpdatedAt = e.now()
	if err := e.store.Save(run); err != nil {
		return nil, err
	}
	return run, nil
}

// syncGaps rebuilds the gap summary from the nodes currently blocked so the
// archive never lists a node that recovered after a rerun.
func (e *Engine) syncGaps(run *model.Run) {
	gaps := make([]string, 0)
	for id, sub := range run.Subs {
		if sub.Status == model.StatusBlocked {
			gaps = append(gaps, id)
		}
	}
	slices.Sort(gaps)
	run.Gaps = gaps
}

// prerequisiteGap returns the first dependency that cannot supply evidence.
func (e *Engine) prerequisiteGap(run *model.Run, sub *model.SubQuestion) (string, bool) {
	for _, dep := range sub.Dependencies {
		depSub := run.Subs[dep]
		result, ok := run.Results[dep]
		if depSub == nil || !ok || result == nil || len(result.Items) == 0 {
			return dep, true
		}
	}
	return "", false
}

func (e *Engine) markBlocked(run *model.Run, sub *model.SubQuestion, dep string) {
	sub.Status = model.StatusBlocked
	status := SubStatusUnknown
	if depSub := run.Subs[dep]; depSub != nil {
		status = depSub.Status
	}
	rootCause := ""
	if depSub := run.Subs[dep]; depSub != nil && depSub.GapReason != "" {
		rootCause = "；根因: " + depSub.GapReason
	}
	sub.GapReason = fmt.Sprintf("缺少前置证据: 依赖 %s 状态为 %s 且无可用结果，停止下一跳%s", dep, status, rootCause)
	sub.UpdatedAt = e.now()
	delete(run.Results, sub.ID)
}

// findResolvedAlias locates a done node with the same fingerprint but a
// different ID, enforcing "重复子问题不得重复调用".
func (e *Engine) findResolvedAlias(run *model.Run, sub *model.SubQuestion) string {
	for id, other := range run.Subs {
		if id == sub.ID || other.Fingerprint != sub.Fingerprint {
			continue
		}
		if other.Status == model.StatusDone && run.Results[id] != nil {
			return id
		}
	}
	return ""
}

func (e *Engine) reuseAlias(run *model.Run, sub *model.SubQuestion, alias string) {
	source := run.Results[alias]
	clone := *source
	clone.SubID = sub.ID
	clone.Updated = e.now()
	run.Results[sub.ID] = &clone
	sub.Status = model.StatusDone
	sub.GapReason = ""
	sub.UpdatedAt = e.now()
}

// runNode performs one recall hop, archives it and merges evidence.
func (e *Engine) runNode(ctx context.Context, run *model.Run, sub *model.SubQuestion) error {
	sub.Status = model.StatusRunning
	sub.UpdatedAt = e.now()
	if err := e.store.Save(run); err != nil {
		return err
	}

	resp := e.recall.Recall(mock.RecallRequest{
		Query:    sub.Query,
		Cursor:   "",
		PageSize: defaultPageSize,
	})

	hop := model.Hop{
		HopNo:     len(run.Hops) + 1,
		SubID:     sub.ID,
		Query:     sub.Query,
		Timestamp: e.now(),
		Items:     ensureItems(resp.Items),
		Missing:   len(resp.Items) == 0,
		Page: model.Page{
			Cursor:     "",
			NextCursor: resp.NextCursor,
			PageNo:     1,
			PageSize:   defaultPageSize,
			HasMore:    resp.HasMore,
		},
	}
	run.Hops = append(run.Hops, hop)

	if hop.Missing {
		sub.Status = model.StatusBlocked
		sub.GapReason = fmt.Sprintf("召回缺口: 查询 %q 第 %d 跳未返回任何候选", sub.Query, hop.HopNo)
		delete(run.Results, sub.ID)
	} else {
		run.Results[sub.ID] = &model.Result{
			SubID:   sub.ID,
			Summary: fmt.Sprintf("基于 %d 条候选合并", len(resp.Items)),
			Items:   ensureItems(resp.Items),
			Updated: e.now(),
		}
		sub.Status = model.StatusDone
		sub.GapReason = ""
	}
	sub.UpdatedAt = e.now()
	run.UpdatedAt = e.now()
	return e.store.Save(run)
}
