package conv_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/lsafjasf/20261204/longconv/internal/conv"
)

var fixedNow = time.Date(2026, 12, 4, 9, 45, 0, 0, time.FixedZone("CST", 8*3600))

func runMockCompression(t *testing.T, lockExtra string) conv.CompressionRecord {
	t.Helper()
	fx := loadMockFixtures(t)
	messages := append([]conv.Message(nil), fx.Messages...)
	if lockExtra != "" {
		if _, err := conv.LockMessage(messages, lockExtra, "test-lock", fixedNow); err != nil {
			t.Fatalf("lock %s: %v", lockExtra, err)
		}
	}
	record, err := conv.Compress(conv.CompressInput{
		Messages:    messages,
		Goals:       fx.Goals,
		Constraints: fx.Constraints,
		Candidates:  fx.Candidates,
	}, conv.CompressOptions{Seq: 1, RecordID: "CMP-TEST", Now: fixedNow})
	if err != nil {
		t.Fatalf("Compress: %v", err)
	}
	return record
}

func TestCompressTriggersAtBudgetThreshold(t *testing.T) {
	fx := loadMockFixtures(t)
	used := conv.ConversationTokens(fx.Messages)
	budget := conv.NewBudget(conv.DefaultBudgetLimit, conv.DefaultTriggerRatio, used)
	if !budget.ShouldCompress() {
		t.Fatalf("mock conversation used=%d should cross threshold=%d", used, budget.Threshold)
	}

	record := runMockCompression(t, "m06")
	if record.Reason != conv.ReasonBudgetThreshold {
		t.Fatalf("reason = %q", record.Reason)
	}
	if record.BeforeTokens <= record.AfterTokens {
		t.Fatalf("compression should reduce tokens: before=%d after=%d", record.BeforeTokens, record.AfterTokens)
	}
	if record.Diff.Stats.DeletedLines <= 10 || record.Diff.Stats.InsertedLines <= 5 {
		t.Fatalf("diff should show substantial changes: %+v", record.Diff.Stats)
	}
}

func TestLockedMessagesNeverDeleted(t *testing.T) {
	record := runMockCompression(t, "m06")

	wantLocked := map[string]bool{"m01": false, "m06": false}
	for _, id := range record.LockedKeptIDs {
		if _, ok := wantLocked[id]; ok {
			wantLocked[id] = true
		}
	}
	for id, found := range wantLocked {
		if !found {
			t.Errorf("locked message %s missing from LockedKeptIDs %v", id, record.LockedKeptIDs)
		}
	}

	byID := map[string]conv.Message{}
	for _, m := range loadMockFixtures(t).Messages {
		byID[m.ID] = m
	}
	for _, id := range []string{"m01", "m06"} {
		content := byID[id].Content
		if !strings.Contains(record.AfterRendered, content) {
			t.Errorf("locked message %s content not verbatim in after render", id)
		}
		if !containsID(record.KeptMessageIDs, id) {
			t.Errorf("locked message %s not in KeptMessageIDs", id)
		}
		if containsID(record.RemovedMessageIDs, id) {
			t.Errorf("locked message %s must not appear in RemovedMessageIDs", id)
		}
	}

	// An old non-locked message outside the tail window is trimmed.
	m02 := byID["m02"]
	if strings.Contains(record.AfterRendered, m02.Content) {
		t.Error("old non-locked message m02 should be folded into summary, not rendered verbatim")
	}
	if !containsID(record.RemovedMessageIDs, "m02") {
		t.Error("m02 should be listed as removed")
	}
}

func TestMockRetentionAndCandidatesApplied(t *testing.T) {
	record := runMockCompression(t, "m06")

	keptIDs := constraintIDSet(record.ConstraintsKept)
	for _, id := range []string{"HC-01", "HC-02", "HC-03"} {
		if !keptIDs[id] {
			t.Errorf("mock-retained constraint %s should be kept, got %v", id, keptIDs)
		}
	}
	if len(record.ConstraintsEvaluated) != 5 {
		t.Fatalf("all 5 mock constraints must be evaluated/audited, got %d", len(record.ConstraintsEvaluated))
	}

	after := record.AfterRendered
	for _, c := range record.ConstraintsKept {
		if !strings.Contains(after, c.Description) {
			t.Errorf("retained constraint %s text missing from after render", c.ID)
		}
	}
	for _, c := range record.ConstraintsEvaluated {
		if !c.Retained && strings.Contains(after, c.Description) {
			t.Errorf("mock-dropped constraint %s must not be rendered", c.ID)
		}
	}

	if record.Summary.CandidateID != "SUM-C2" {
		t.Fatalf("expected highest-score candidate SUM-C2, got %q", record.Summary.CandidateID)
	}
	if record.Summary.RecomputedScope != conv.ScopeFull || record.Summary.Version != 1 {
		t.Fatalf("first summary should be full v1: %+v", record.Summary)
	}
	if !strings.Contains(after, "SUM-C2") {
		t.Error("selected candidate id should be visible in after render")
	}

	goalIDs := goalIDSet(record.GoalsKept)
	if !goalIDs["G-01"] || !goalIDs["G-02"] || goalIDs["G-03"] {
		t.Errorf("only active goals G-01/G-02 should be kept, got %v", goalIDs)
	}

	toolIDs := make([]string, 0, len(record.ToolResultsKept))
	for _, m := range record.ToolResultsKept {
		toolIDs = append(toolIDs, m.ID)
	}
	if strings.Join(toolIDs, ",") != "m13,m18,m23" {
		t.Errorf("recent tool window = %v, want [m13 m18 m23]", toolIDs)
	}
}

func TestCompressBelowThresholdRequiresForce(t *testing.T) {
	short := conv.CompressInput{
		Messages:   []conv.Message{{ID: "x1", Role: conv.RoleUser, Content: "你好"}},
		Candidates: []conv.SummaryCandidate{{ID: "C1", Score: 1, Text: "摘要"}},
	}
	_, err := conv.Compress(short, conv.CompressOptions{Now: fixedNow})
	if !errors.Is(err, conv.ErrBudgetNotTriggered) {
		t.Fatalf("expected ErrBudgetNotTriggered, got %v", err)
	}
	record, err := conv.Compress(short, conv.CompressOptions{Now: fixedNow, Force: true})
	if err != nil {
		t.Fatalf("force compression should succeed: %v", err)
	}
	if record.Summary.CandidateID != "C1" {
		t.Fatalf("forced record candidate = %q", record.Summary.CandidateID)
	}
}

func containsID(ids []string, want string) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

func constraintIDSet(cs []conv.HardConstraint) map[string]bool {
	m := map[string]bool{}
	for _, c := range cs {
		m[c.ID] = true
	}
	return m
}

func goalIDSet(gs []conv.Goal) map[string]bool {
	m := map[string]bool{}
	for _, g := range gs {
		m[g.ID] = true
	}
	return m
}
