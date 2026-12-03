package engine

import (
	"context"
	"fmt"
	"slices"

	"github.com/lsafjasf/20261204/retrieval/internal/mock"
	"github.com/lsafjasf/20261204/retrieval/internal/model"
)

const defaultPageSize = 3

// isRerunnable reports whether a node may be recomputed by a branch rerun.
// Blocked nodes are included because a rerun can unblock them once their
// prerequisites recover; done/pending/running nodes are left untouched.
func isRerunnable(status model.SubStatus) bool {
	return status == model.StatusStale ||
		status == model.StatusCanceled ||
		status == model.StatusBlocked
}

// ReadPage performs an explicit paged recall for a sub-question and archives
// the hop so every page remains readable from the JSON archive.
func (e *Engine) ReadPage(ctx context.Context, runID, subID, cursor string) (*model.Hop, error) {
	run, err := e.store.Get(runID)
	if err != nil {
		return nil, err
	}
	sub, ok := run.Subs[subID]
	if !ok {
		return nil, fmt.Errorf("sub-question %s not found", subID)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	pageNo := 1
	for _, hop := range run.Hops {
		if hop.SubID == subID {
			pageNo++
		}
	}

	resp := e.recall.Recall(mock.RecallRequest{
		Query:    sub.Query,
		Cursor:   cursor,
		PageSize: defaultPageSize,
	})
	hop := model.Hop{
		HopNo:     len(run.Hops) + 1,
		SubID:     subID,
		Query:     sub.Query,
		Timestamp: e.now(),
		Items:     ensureItems(resp.Items),
		Missing:   len(resp.Items) == 0,
		Page: model.Page{
			Cursor:     cursor,
			NextCursor: resp.NextCursor,
			PageNo:     pageNo,
			PageSize:   defaultPageSize,
			HasMore:    resp.HasMore,
		},
	}
	run.Hops = append(run.Hops, hop)
	run.UpdatedAt = e.now()
	if err := e.store.Save(run); err != nil {
		return nil, err
	}
	return &hop, nil
}

// HopsFor returns the archived pages of one sub-question in hop order.
func (e *Engine) HopsFor(runID, subID string) ([]model.Hop, error) {
	run, err := e.store.Get(runID)
	if err != nil {
		return nil, err
	}
	if _, ok := run.Subs[subID]; !ok {
		return nil, fmt.Errorf("sub-question %s not found", subID)
	}
	hops := make([]model.Hop, 0)
	for _, hop := range run.Hops {
		if hop.SubID == subID {
			hops = append(hops, hop)
		}
	}
	return hops, nil
}

// UpdateSubQuestion edits a sub-question (text/query/dependencies). The node
// and every transitive dependent are marked stale and lose their results, so
// the next execution reruns only the affected branch. An unchanged edit is
// rejected so a repeated call cannot trigger duplicate retrieval.
func (e *Engine) UpdateSubQuestion(runID, subID, text string, deps []string) (*model.Run, error) {
	run, err := e.store.Get(runID)
	if err != nil {
		return nil, err
	}
	sub, ok := run.Subs[subID]
	if !ok {
		return nil, fmt.Errorf("sub-question %s not found", subID)
	}

	deps = append([]string(nil), deps...)
	slices.Sort(deps)
	textChanged := text != "" && text != sub.Text
	depsChanged := !slices.Equal(deps, append([]string(nil), sub.Dependencies...))
	if !textChanged && !depsChanged {
		return nil, fmt.Errorf("%w: %s 内容与依赖均未变化", ErrConflict, subID)
	}

	if textChanged {
		sub.Text = text
	}
	if depsChanged {
		sub.Dependencies = deps
	}
	sub.Query = buildQuery(run.Question, sub.Text, sub.Dependencies)
	sub.Fingerprint = mock.Fingerprint(sub.Text, sub.Dependencies)

	affected := e.transitiveDependents(run, subID)
	affected = append(affected, subID)
	for _, id := range affected {
		node := run.Subs[id]
		// Forcibly move blocked/canceled dependents back to stale: their
		// evidence base changed, so they must be re-evaluated on rerun.
		node.Status = model.StatusStale
		node.GapReason = ""
		node.UpdatedAt = e.now()
		delete(run.Results, id)
	}

	if _, err := e.validate(run); err != nil {
		return nil, fmt.Errorf("编辑后 DAG 非法: %w", err)
	}
	run.UpdatedAt = e.now()
	if err := e.store.Save(run); err != nil {
		return nil, err
	}
	return run, nil
}

// RerunBranch re-executes the affected (stale) branch in topological order.
// Nodes outside the branch keep their archived results untouched.
func (e *Engine) RerunBranch(ctx context.Context, runID string) (*model.Run, error) {
	run, err := e.store.Get(runID)
	if err != nil {
		return nil, err
	}
	order, err := e.validate(run)
	if err != nil {
		return nil, err
	}

	anyRunnable := false
	for _, sub := range run.Subs {
		if isRerunnable(sub.Status) {
			anyRunnable = true
		}
	}
	if !anyRunnable {
		return nil, fmt.Errorf("%w: 没有待重跑的失效分支", ErrConflict)
	}

	for _, id := range order {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		sub := run.Subs[id]
		if !isRerunnable(sub.Status) {
			continue
		}
		if blockedBy, gap := e.prerequisiteGap(run, sub); gap {
			e.markBlocked(run, sub, blockedBy)
			continue
		}
		if alias := e.findResolvedAlias(run, sub); alias != "" {
			e.reuseAlias(run, sub, alias)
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

// UndoResult removes one sub-question's result and archives the previous
// value in undos.json. Dependents become stale because their evidence base
// changed. Undoing an already undone/pending node is rejected.
func (e *Engine) UndoResult(runID, subID, reason string) (*model.UndoRecord, error) {
	run, err := e.store.Get(runID)
	if err != nil {
		return nil, err
	}
	sub, ok := run.Subs[subID]
	if !ok {
		return nil, fmt.Errorf("sub-question %s not found", subID)
	}
	result, ok := run.Results[subID]
	if !ok {
		return nil, fmt.Errorf("%w: %s 没有可撤销的结果", ErrConflict, subID)
	}

	record := model.UndoRecord{
		ID:        fmt.Sprintf("undo-%d", len(run.Undos)+1),
		Timestamp: e.now(),
		SubID:     subID,
		Reason:    reason,
		Previous:  *result,
	}
	run.Undos = append(run.Undos, record)
	delete(run.Results, subID)
	sub.Status = model.StatusCanceled
	sub.GapReason = "结果已由用户撤销"
	sub.UpdatedAt = e.now()

	for _, id := range e.transitiveDependents(run, subID) {
		node := run.Subs[id]
		node.Status = model.StatusStale
		node.GapReason = fmt.Sprintf("上游 %s 结果被撤销，证据基线失效", subID)
		node.UpdatedAt = e.now()
		delete(run.Results, id)
	}

	run.UpdatedAt = e.now()
	if err := e.store.Save(run); err != nil {
		return nil, err
	}
	return &record, nil
}

// transitiveDependents returns all nodes that (transitively) depend on root.
func (e *Engine) transitiveDependents(run *model.Run, root string) []string {
	visited := map[string]bool{}
	queue := []string{root}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for id, sub := range run.Subs {
			if visited[id] || !slices.Contains(sub.Dependencies, current) {
				continue
			}
			visited[id] = true
			queue = append(queue, id)
		}
	}
	out := make([]string, 0, len(visited))
	for id := range visited {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// Get loads a run for read-back.
func (e *Engine) Get(runID string) (*model.Run, error) {
	return e.store.Get(runID)
}
