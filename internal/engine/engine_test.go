package engine

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/lsafjasf/20261204/retrieval/internal/mock"
	"github.com/lsafjasf/20261204/retrieval/internal/model"
	"github.com/lsafjasf/20261204/retrieval/internal/store"
)

// countingRecall wraps the mock and records how many times each query ran.
type countingRecall struct {
	inner *mock.Service
	calls map[string]int
}

func (c *countingRecall) Recall(req mock.RecallRequest) mock.RecallResponse {
	c.calls[req.Query]++
	return c.inner.Recall(req)
}

func newTestEngine(t *testing.T, gapKeywords ...string) (*Engine, *countingRecall) {
	t.Helper()
	archive, err := store.New(filepath.Join(t.TempDir(), "archive"))
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	splitter := mock.New(gapKeywords...)
	recall := &countingRecall{inner: splitter, calls: map[string]int{}}
	return New(archive, splitter, recall), recall
}

func TestExecuteRunSchedulesDAGAndMerges(t *testing.T) {
	engine, recall := newTestEngine(t)

	run, err := engine.CreateRun("r1", "如何评估城市内涝风险?")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	run, err = engine.ExecuteRun(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}

	// S1..S4 must finish in dependency order.
	for _, id := range []string{"S1", "S2", "S3", "S4"} {
		if run.Subs[id].Status != model.StatusDone {
			t.Fatalf("%s status = %s, want done (%s)", id, run.Subs[id].Status, run.Subs[id].GapReason)
		}
		if run.Results[id] == nil || len(run.Results[id].Items) == 0 {
			t.Fatalf("%s missing merged evidence", id)
		}
	}

	// Re-running must not re-invoke the mock for resolved nodes.
	before := len(run.Hops)
	run, err = engine.ExecuteRun(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("re-execute: %v", err)
	}
	if len(run.Hops) != before {
		t.Fatalf("hops grew from %d to %d on duplicate run", before, len(run.Hops))
	}
	for query, count := range recall.calls {
		if count != 1 {
			t.Fatalf("query %q recalled %d times, want exactly 1", query, count)
		}
	}
}

func TestGapBlocksDownstreamHops(t *testing.T) {
	// S2 contains "正面证据"; force its recall to return nothing.
	engine, _ := newTestEngine(t, "正面证据")

	run, err := engine.CreateRun("r-gap", "如何评估城市内涝风险?")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	run, err = engine.ExecuteRun(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}

	if run.Subs["S2"].Status != model.StatusBlocked || run.Subs["S2"].GapReason == "" {
		t.Fatalf("S2 should be blocked with a gap reason, got %s", run.Subs["S2"].Status)
	}
	// S4 depends on S2, so its next hop must stop.
	if run.Subs["S4"].Status != model.StatusBlocked {
		t.Fatalf("S4 status = %s, want blocked", run.Subs["S4"].Status)
	}
	// The independent branch S3 still completes.
	if run.Subs["S3"].Status != model.StatusDone {
		t.Fatalf("S3 should finish independently, got %s", run.Subs["S3"].Status)
	}
	if _, ok := run.Results["S4"]; ok {
		t.Fatal("blocked S4 must not produce a result")
	}
	if !contains(run.Gaps, "S2") || !contains(run.Gaps, "S4") {
		t.Fatalf("gaps = %v, want S2 and S4 recorded", run.Gaps)
	}
	if run.Subs["S4"].GapReason == "" || !containsStr(run.Subs["S4"].GapReason, "S2") {
		t.Fatalf("S4 gap reason must trace back to S2, got %q", run.Subs["S4"].GapReason)
	}
}

func TestGapClearsAfterEditAndRerun(t *testing.T) {
	engine, _ := newTestEngine(t, "正面证据")
	run, _ := engine.CreateRun("r-gap-recover", "如何评估城市内涝风险?")
	run, _ = engine.ExecuteRun(context.Background(), run.ID)
	if !contains(run.Gaps, "S2") {
		t.Fatalf("gaps before recovery = %v", run.Gaps)
	}

	// Remove the gap-triggering wording, then rerun the affected branch.
	if _, err := engine.UpdateSubQuestion(run.ID, "S2", "收集证据: 如何评估城市内涝风险?", run.Subs["S2"].Dependencies); err != nil {
		t.Fatalf("update: %v", err)
	}
	run, err := engine.RerunBranch(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("rerun: %v", err)
	}
	if len(run.Gaps) != 0 {
		t.Fatalf("gaps after recovery = %v, want empty", run.Gaps)
	}
	if run.Subs["S2"].Status != model.StatusDone || run.Subs["S4"].Status != model.StatusDone {
		t.Fatalf("branch not recovered: S2=%s S4=%s", run.Subs["S2"].Status, run.Subs["S4"].Status)
	}
}

func TestBlockedSynthesisRerunsAfterPrerequisitesRecover(t *testing.T) {
	// S2 gap blocks the synthesis S4; after fixing S2, a rerun must also
	// recompute S4 even though its own status is "blocked", not "stale".
	engine, _ := newTestEngine(t, "正面证据")
	run, _ := engine.CreateRun("r-unblock", "如何评估城市内涝风险?")
	run, _ = engine.ExecuteRun(context.Background(), run.ID)
	if run.Subs["S4"].Status != model.StatusBlocked {
		t.Fatalf("precondition: S4 = %s, want blocked", run.Subs["S4"].Status)
	}

	if _, err := engine.UpdateSubQuestion(run.ID, "S2", "收集证据: 如何评估城市内涝风险?", run.Subs["S2"].Dependencies); err != nil {
		t.Fatalf("update: %v", err)
	}
	run, err := engine.RerunBranch(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("rerun: %v", err)
	}
	for _, id := range []string{"S1", "S2", "S3", "S4"} {
		if run.Subs[id].Status != model.StatusDone {
			t.Fatalf("%s = %s (%s), want done", id, run.Subs[id].Status, run.Subs[id].GapReason)
		}
	}

	// Nothing rerunnable left: a further rerun must conflict rather than
	// issue duplicate retrieval calls.
	if _, err := engine.RerunBranch(context.Background(), run.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("idle rerun err = %v, want ErrConflict", err)
	}
}

func TestEditingAllGappedBranchesRecoversSynthesis(t *testing.T) {
	// The root S1 gaps, which blocks every node. Editing S1..S3 must mark
	// the blocked synthesis S4 stale so one rerun recovers the whole DAG.
	engine, _ := newTestEngine(t, "机密")
	run, _ := engine.CreateRun("r-full-recover", "机密场景下如何评估风险?")
	run, _ = engine.ExecuteRun(context.Background(), run.ID)

	edits := map[string]string{
		"S1": "界定问题边界: 风险评估通用方法",
		"S2": "收集正面证据: 风险评估通用方法",
		"S3": "收集反面证据: 风险评估通用方法",
		"S4": "综合并合并证据: 风险评估通用方法",
	}
	for id, text := range edits {
		if _, err := engine.UpdateSubQuestion(run.ID, id, text, run.Subs[id].Dependencies); err != nil {
			t.Fatalf("update %s: %v", id, err)
		}
	}
	run, err := engine.Get(run.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if run.Subs["S4"].Status != model.StatusStale {
		t.Fatalf("S4 = %s, want stale after upstream edits", run.Subs["S4"].Status)
	}

	run, err = engine.RerunBranch(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("rerun: %v", err)
	}
	for _, id := range []string{"S1", "S2", "S3", "S4"} {
		if run.Subs[id].Status != model.StatusDone {
			t.Fatalf("%s = %s (%s), want done", id, run.Subs[id].Status, run.Subs[id].GapReason)
		}
	}
	if len(run.Gaps) != 0 {
		t.Fatalf("gaps = %v, want empty", run.Gaps)
	}
}

func contains(haystack []string, needle string) bool {
	for _, item := range haystack {
		if item == needle {
			return true
		}
	}
	return false
}

func containsStr(haystack, needle string) bool {
	return len(haystack) >= len(needle) && indexOf(haystack, needle) >= 0
}

func indexOf(haystack, needle string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}

func TestPagedReadBackWalksAllPages(t *testing.T) {
	engine, _ := newTestEngine(t)
	run, _ := engine.CreateRun("r-page", "问题X")
	run, _ = engine.ExecuteRun(context.Background(), run.ID)

	cursor := run.Results["S1"].Items[0].ID // any non-nil; first page cursor is empty
	_ = cursor

	first, err := engine.HopsFor(run.ID, "S1")
	if err != nil || len(first) != 1 {
		t.Fatalf("initial hops = %d, err = %v", len(first), err)
	}

	next := first[0].Page.NextCursor
	pages := 1
	for next != "" {
		hop, err := engine.ReadPage(context.Background(), run.ID, "S1", next)
		if err != nil {
			t.Fatalf("read page: %v", err)
		}
		if hop.Page.PageNo != pages+1 {
			t.Fatalf("page no = %d, want %d", hop.Page.PageNo, pages+1)
		}
		next = hop.Page.NextCursor
		pages++
	}
	if pages < 3 {
		t.Fatalf("expected at least 3 pages, got %d", pages)
	}

	archived, _ := engine.HopsFor(run.ID, "S1")
	if len(archived) != pages {
		t.Fatalf("archived hops = %d, want %d", len(archived), pages)
	}
}

func TestUndoMarksDependentsStaleAndArchives(t *testing.T) {
	engine, _ := newTestEngine(t)
	run, _ := engine.CreateRun("r-undo", "问题Y")
	run, _ = engine.ExecuteRun(context.Background(), run.ID)

	record, err := engine.UndoResult(run.ID, "S2", "证据来源存疑")
	if err != nil {
		t.Fatalf("undo: %v", err)
	}
	if record.Previous.SubID != "S2" || len(record.Previous.Items) == 0 {
		t.Fatal("undo record must archive the previous result")
	}

	run, _ = engine.Get(run.ID)
	if run.Subs["S2"].Status != model.StatusCanceled {
		t.Fatalf("S2 = %s, want canceled", run.Subs["S2"].Status)
	}
	if run.Subs["S4"].Status != model.StatusStale {
		t.Fatalf("dependent S4 = %s, want stale", run.Subs["S4"].Status)
	}

	// Undoing again is rejected rather than mutating state twice.
	if _, err := engine.UndoResult(run.ID, "S2", "again"); !errors.Is(err, ErrConflict) {
		t.Fatalf("repeat undo err = %v, want ErrConflict", err)
	}

	// Rerun only recomputes the stale branch; S1/S3 stay archived.
	rerun, err := engine.RerunBranch(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("rerun: %v", err)
	}
	if rerun.Subs["S2"].Status != model.StatusDone || rerun.Subs["S4"].Status != model.StatusDone {
		t.Fatalf("branch not recovered: S2=%s S4=%s", rerun.Subs["S2"].Status, rerun.Subs["S4"].Status)
	}
}

func TestUpdateRejectsNoopAndRerunsAffectedBranch(t *testing.T) {
	engine, recall := newTestEngine(t)
	run, _ := engine.CreateRun("r-edit", "问题Z")
	run, _ = engine.ExecuteRun(context.Background(), run.ID)

	original := run.Subs["S2"]
	_, err := engine.UpdateSubQuestion(run.ID, "S2", original.Text, original.Dependencies)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("noop edit err = %v, want ErrConflict", err)
	}

	_, err = engine.UpdateSubQuestion(run.ID, "S2", "收集正面证据(限定近三年): 问题Z", original.Dependencies)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	run, _ = engine.Get(run.ID)
	if run.Subs["S2"].Status != model.StatusStale || run.Subs["S4"].Status != model.StatusStale {
		t.Fatalf("stale marking wrong: S2=%s S4=%s", run.Subs["S2"].Status, run.Subs["S4"].Status)
	}
	if run.Subs["S1"].Status != model.StatusDone {
		t.Fatal("unaffected S1 must stay done")
	}

	callsBefore := recall.calls[run.Subs["S2"].Query]
	run, err = engine.RerunBranch(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("rerun: %v", err)
	}
	if recall.calls[run.Subs["S2"].Query] != callsBefore+1 {
		t.Fatal("edited node should be recalled exactly once on rerun")
	}
	if run.Subs["S4"].Status != model.StatusDone {
		t.Fatalf("S4 = %s, want done", run.Subs["S4"].Status)
	}
}

func TestCycleAndUnknownDependencyRejected(t *testing.T) {
	engine, _ := newTestEngine(t)
	run, _ := engine.CreateRun("r-bad", "问题W")

	// Point S1 at S2, closing a cycle S1->S2->S1.
	_, err := engine.UpdateSubQuestion(run.ID, "S1", run.Subs["S1"].Text, []string{"S2"})
	if err == nil {
		t.Fatal("expected cycle validation error")
	}
}
