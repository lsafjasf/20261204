package planner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"contextbudget/internal/mockresp"
	"contextbudget/internal/model"
)

func loadFixture(t *testing.T, name string) *model.Request {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	var req model.Request
	if err := json.Unmarshal(raw, &req); err != nil {
		t.Fatalf("decode fixture %s: %v", name, err)
	}
	return &req
}

func loadTestMock(t *testing.T) *mockresp.File {
	t.Helper()
	mockFile, err := mockresp.Load(filepath.Join("..", "..", "mock", "constraint_responses.json"))
	if err != nil {
		t.Fatalf("load mock registry: %v", err)
	}
	return mockFile
}

func itemByID(snapshot *Snapshot, id string) *Item {
	for _, layer := range snapshot.Layers {
		for i := range layer.Items {
			if layer.Items[i].ID == id {
				return &layer.Items[i]
			}
		}
	}
	return nil
}

// goldenAfterSHA pins the exact deterministic compression output reproduced
// from the reference demo artifacts.
var goldenAfterSHA = map[string]string{
	"LK-101":         "977c52616de80f0940d3168eceacd1bf617f348895c3c7beb4d5f55c86139c41",
	"GN-01":          "10d7cd50e253f6d727395b887400c422a07401faa4a0aa094f7dfa81075a7db8",
	"GN-02":          "827daa0d4a9bd01140357ead83b760688506bd55037f5284327ca770c983fa2b",
	"history-turn-1": "1fa22642eecf3548abccda90b71cdec3db0901c45811d3abfac034b1f469c39a",
	"history-turn-2": "9050e9d39970cf054981b6f9104234b9a85bd3b7a07212839d41781a2ae5e279",
	"history-turn-3": "955020bea686766ac415b88bfeaf7e8a9d83b7c6869f1c125473f0bb82172be0",
	"history-turn-4": "a8b0929f175a43f24333f6bf390a07e875c20e56532c5aaa015556433ca6c1d8",
	"history-turn-5": "fe029125f621208d6fe9bb217777b1fc13fde379378af00b36e9578fc221311f",
	"history-turn-6": "3ba3760165548cb02e07a1190f450cf9d45b59e4d605d36f52c273b6843c86d8",
	"goal.statement": "8ad3cbc2120ba1feb578fcadce97f8f65414f2149adb6fd039fccb5e9e6e125b",
	"LK-201":         "753562175d70d9577a536e8f2b727fb23044b841215feff3af2a92a83b3d8260",
}

func TestBuildFitScenarioPassesBudgetAndMatchesGolden(t *testing.T) {
	req := loadFixture(t, "context-fit.input.json")
	outcome := Build(req, loadTestMock(t), Artifacts{
		InputJSON:     "/tmp/context-fit.json",
		WritebackJSON: "/tmp/context-fit.json",
		ReportJSON:    "/tmp/fit-report/budget-report.json",
		BudgetPage:    "/tmp/fit-report/budget.html",
		MockFile:      "/tmp/mock/constraint_responses.json",
	})
	r := outcome.Report

	if outcome.ExitCode != 0 {
		t.Fatalf("exit code = %d, want 0", outcome.ExitCode)
	}
	if r.Status != StatusReady {
		t.Fatalf("status = %q, want ready", r.Status)
	}
	if r.Budget.InputAllowanceTokens != 2176 {
		t.Fatalf("allowance = %d, want 2176", r.Budget.InputAllowanceTokens)
	}
	if r.Budget.BeforeTotalTokens != 2880 || r.Budget.AfterTotalTokens != 1817 {
		t.Fatalf("totals = %d -> %d, want 2880 -> 1817", r.Budget.BeforeTotalTokens, r.Budget.AfterTotalTokens)
	}
	if r.Budget.SavedTokens != 1063 || r.Budget.RemainingTokens != 359 || !r.Budget.Fits {
		t.Fatalf("budget arithmetic wrong: %+v", r.Budget)
	}
	final := r.Compression.Final
	if final.LockedTokens != 538 || final.GoalTokens != 383 || final.HistoryTokens != 864 ||
		final.OverheadTokens != 32 || final.TotalTokens != 1817 {
		t.Fatalf("final ledger = %+v", final)
	}
	if len(r.Compression.Steps) != 13 {
		t.Fatalf("steps = %d, want 13", len(r.Compression.Steps))
	}
	if len(r.Compression.MockCalls) != 3 {
		t.Fatalf("mock calls = %d, want 3", len(r.Compression.MockCalls))
	}
	if r.Compression.Rounds != 1 {
		t.Fatalf("rounds = %d, want 1", r.Compression.Rounds)
	}
	if r.Dispatch == nil || !r.Dispatch.Dispatched || r.Dispatch.MockResponseID != "MOCK-COMP-FIT-002" ||
		r.Dispatch.CompletionTokens != 46 {
		t.Fatalf("dispatch = %+v", r.Dispatch)
	}
	if r.OverlimitSource != nil {
		t.Fatalf("fit scenario must not carry an overlimit source")
	}

	fitGoldenIDs := []string{"LK-101", "GN-01", "GN-02", "goal.statement",
		"history-turn-1", "history-turn-2", "history-turn-3", "history-turn-4", "history-turn-5", "history-turn-6"}
	for _, id := range fitGoldenIDs {
		wantSHA := goldenAfterSHA[id]
		item := itemByID(r.Compression, id)
		if item == nil {
			t.Errorf("missing snapshot item %s", id)
			continue
		}
		if item.AfterSHA256 != wantSHA {
			t.Errorf("%s after sha = %s, want %s (tokens %d)", id, item.AfterSHA256, wantSHA, item.AfterTokens)
		}
	}

	// Hard constraints in the fit scenario stay verbatim with stable fingerprints.
	for _, id := range []string{"HC-001", "HC-002", "HC-003"} {
		item := itemByID(r.Compression, id)
		if item == nil || item.BeforeSHA256 != item.AfterSHA256 || !item.Hard {
			t.Fatalf("hard item %s not retained verbatim: %+v", id, item)
		}
	}
}

func TestBuildHardOverflowStopsAtHardGateAndAttributesSources(t *testing.T) {
	req := loadFixture(t, "context-hard-overflow.input.json")
	outcome := Build(req, loadTestMock(t), Artifacts{
		InputJSON:     "/tmp/context-hard-overflow.json",
		WritebackJSON: "/tmp/context-hard-overflow.json",
		ReportJSON:    "/tmp/hard-report/budget-report.json",
		BudgetPage:    "/tmp/hard-report/budget.html",
		MockFile:      "/tmp/mock/constraint_responses.json",
	})
	r := outcome.Report

	if outcome.ExitCode != 2 {
		t.Fatalf("exit code = %d, want 2", outcome.ExitCode)
	}
	if r.Status != StatusStopped || r.StopCode != StopCodeHardFloor {
		t.Fatalf("status/stop = %s/%s", r.Status, r.StopCode)
	}
	ol := r.OverlimitSource
	if ol == nil {
		t.Fatal("overlimit source is nil")
	}
	if ol.InputAllowanceTokens != 1408 || ol.RequiredInputTokens != 1660 || ol.DeficitTokens != 252 {
		t.Fatalf("hard arithmetic wrong: allowance=%d required=%d deficit=%d",
			ol.InputAllowanceTokens, ol.RequiredInputTokens, ol.DeficitTokens)
	}
	if ol.Stage != "hard_gate" || r.Compression.StopStage != "hard_gate" || r.Compression.Rounds != 0 {
		t.Fatalf("stop stage/rounds wrong: stage=%q snapshotStage=%q rounds=%d",
			ol.Stage, r.Compression.StopStage, r.Compression.Rounds)
	}
	wantTokens := []int{505, 404, 361, 358}
	wantIDs := []string{"HARD-01", "HARD-02", "HARD-03", "HARD-04"}
	wantSHA := []string{
		"617c22b7cb17814bc564d392b203342a921cc2d23f6e7e6d0f6f4fc010b2a36b",
		"93c81aad9561329bf39bcd1753e244dd120c0fa699c6aa2af09ec0e7f302060b",
		"78743a6bec91b279fbc388d4bd51d51ca9212b676c6dbb3dd1e966094fcced6d",
		"8cce456c7d8f32bfb1e5ca33261e138beb49105196f5ec0f670d1c8e38a7fa60",
	}
	if len(ol.Sources) != 4 {
		t.Fatalf("sources = %d, want 4", len(ol.Sources))
	}
	for i, src := range ol.Sources {
		if src.ItemID != wantIDs[i] || src.Tokens != wantTokens[i] {
			t.Errorf("source[%d] = %s/%d, want %s/%d (order by tokens desc)", i, src.ItemID, src.Tokens, wantIDs[i], wantTokens[i])
		}
		if src.SHA256 != wantSHA[i] {
			t.Errorf("source %s sha = %s", src.ItemID, src.SHA256)
		}
		if !src.Hard || src.Layer != "locked" || src.LayerLabel != "锁定内容" {
			t.Errorf("source %s layer/hard wrong: %+v", src.ItemID, src)
		}
	}
	if ol.LargestSource.ItemID != "HARD-01" || ol.LargestSource.Tokens != 505 {
		t.Fatalf("largest source = %s/%d", ol.LargestSource.ItemID, ol.LargestSource.Tokens)
	}
	if ol.Sources[0].SharePct != 30.42 {
		t.Fatalf("HARD-01 share = %v, want 30.42", ol.Sources[0].SharePct)
	}

	// Hard constraint texts must be byte-for-byte unchanged in the snapshot.
	for _, id := range wantIDs {
		item := itemByID(r.Compression, id)
		if item == nil {
			t.Fatalf("missing hard item %s", id)
		}
		if item.BeforeSHA256 != item.AfterSHA256 || item.AfterTokens != item.BeforeTokens || item.Changed {
			t.Fatalf("hard item %s mutated: %+v", id, item)
		}
		if item.Action != "mock_retain_verbatim" {
			t.Fatalf("hard item %s action = %q, want mock_retain_verbatim", id, item.Action)
		}
	}

	// Goal and history are deferred, not compressed.
	for _, id := range []string{"goal.statement", "GN-H1", "history-turn-1", "history-turn-4"} {
		item := itemByID(r.Compression, id)
		if item == nil || item.Action != "deferred_by_hard_gate" || item.Changed {
			t.Fatalf("item %s should be deferred unchanged: %+v", id, item)
		}
	}

	if len(r.Compression.Steps) != 5 || len(r.Compression.MockCalls) != 4 {
		t.Fatalf("hard steps=%d mockCalls=%d, want 5/4", len(r.Compression.Steps), len(r.Compression.MockCalls))
	}
	if r.Budget.AfterTotalTokens != 2338 || r.Budget.RemainingTokens != -930 || r.Budget.Fits {
		t.Fatalf("hard budget block wrong: %+v", r.Budget)
	}
	if r.Dispatch != nil {
		t.Fatal("hard stop must not produce a dispatch")
	}
	if lk := itemByID(r.Compression, "LK-201"); lk == nil || lk.AfterTokens != 218 || lk.AfterSHA256 != goldenAfterSHA["LK-201"] {
		t.Fatalf("LK-201 compression wrong: %+v", lk)
	}
}
