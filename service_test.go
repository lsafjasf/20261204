package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func nowUTC() time.Time { return time.Now().UTC() }

func newTestService(t *testing.T) *Service {
	t.Helper()
	store := NewStore(filepath.Join(t.TempDir(), "prompt-governance.json"))
	svc := NewService(store)
	if err := svc.Bootstrap(); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	return svc
}

func TestUpdateRuleReportsAffectedSamples(t *testing.T) {
	svc := newTestService(t)
	safeText := "付款工具执行 execute_transfer 前必须二次确认，并把结果写入审计日志。"
	result, err := svc.UpdateRule("tool-transfer", UpdateRuleRequest{
		Text: &safeText, Actor: "样例编辑者",
	})
	if err != nil {
		t.Fatalf("update rule: %v", err)
	}
	if result.AffectedCount < 2 {
		t.Fatalf("expected affected local mock samples, got %d", result.AffectedCount)
	}
	if len(result.ResolvedConflictIDs) < 2 {
		t.Fatalf("expected confirmation and logging conflicts to clear, got %v", result.ResolvedConflictIDs)
	}
	if result.AffectedSamples[0].BeforeAnswerText == "" || result.AffectedSamples[0].AfterAnswerText == "" {
		t.Fatalf("impact should include mock answer text: %+v", result.AffectedSamples[0])
	}

	open := 0
	for _, conflict := range svc.state.CurrentConflicts {
		if conflict.Status == ConflictOpen {
			open++
		}
	}
	if open != 1 {
		t.Fatalf("expected disclosure conflict to remain open, got %d open", open)
	}
}

func TestUnresolvedConflictsBlockPublishAndReasonsPersist(t *testing.T) {
	svc := newTestService(t)
	_, err := svc.Publish(PublishRequest{Name: "blocked", Actor: "本地编辑者"})
	var blocked *BlockedError
	if !errors.As(err, &blocked) || blocked.Code != "UNRESOLVED_CONFLICTS" {
		t.Fatalf("expected unresolved conflict block, got %v", err)
	}

	result, err := svc.ResolveAll(ResolveAllRequest{Reason: "端到端测试采纳裁决", Actor: "本地编辑者"})
	if err != nil {
		t.Fatalf("resolve all: %v", err)
	}
	if result.RemainingOpen != 0 {
		t.Fatalf("expected all conflicts resolved, got %d", result.RemainingOpen)
	}
	if !result.SampleValidation.Passed {
		t.Fatalf("sample set should pass after arbitration: %+v", result.SampleValidation)
	}

	published, err := svc.Publish(PublishRequest{Name: "v3 测试发布", Note: "样例与裁决理由入盘", Actor: "本地编辑者"})
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if published.Version.Number != 3 {
		t.Fatalf("expected version 3, got %d", published.Version.Number)
	}
	if !published.SampleValidation.Passed {
		t.Fatal("published sample validation should pass")
	}

	raw, err := svc.Raw()
	if err != nil {
		t.Fatalf("raw state: %v", err)
	}
	var state State
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatalf("persisted JSON invalid: %v", err)
	}
	if len(state.Versions) != 3 {
		t.Fatalf("expected historical versions in JSON, got %d", len(state.Versions))
	}
	if len(state.Resolutions) == 0 {
		t.Fatal("arbitration reasons were not persisted")
	}
	last := state.Versions[len(state.Versions)-1]
	if last.Note != "样例与裁决理由入盘" {
		t.Fatalf("version note not persisted: %q", last.Note)
	}
	foundReason := false
	for _, resolution := range state.Resolutions {
		if resolution.Reason != "" && resolution.Actor == "本地编辑者" {
			foundReason = true
		}
	}
	if !foundReason {
		t.Fatal("expected persisted arbitration reason and actor")
	}
}

func TestRollbackValidatesSampleSetBeforeApply(t *testing.T) {
	svc := newTestService(t)
	now := nowUTC()
	badRules := cloneRules(baseRules(now))
	for i := range badRules {
		if badRules[i].ID == "sys-guardrails" {
			badRules[i].Enabled = false
		}
	}
	bad := Version{
		ID: "ver-test-bad", Number: 99, Name: "有问题的候选版本",
		Status: "archived", CreatedAt: now, PublishedAt: now, Actor: "测试",
		Rules: badRules, Conflicts: detectConflicts(badRules, svc.state.Priorities, nil, svc.state.Samples),
		Resolutions:        map[string]ConflictResolution{},
		SampleValidation:   validateSamples(badRules, svc.state.Samples, detectConflicts(badRules, svc.state.Priorities, nil, svc.state.Samples), svc.state.Priorities),
		PriorityValidation: svc.state.PriorityValidation,
		Priorities:         clonePriorities(svc.state.Priorities),
	}
	candidate := cloneState(svc.state)
	candidate.Versions = append(candidate.Versions, bad)
	if err := svc.store.Save(candidate); err != nil {
		t.Fatalf("save bad version fixture: %v", err)
	}
	reloaded := NewService(svc.store)
	if err := reloaded.Bootstrap(); err != nil {
		t.Fatalf("reload: %v", err)
	}

	_, err := reloaded.Rollback(bad.ID, RollbackRequest{Reason: "应被样例集阻止", Actor: "测试"})
	var blocked *BlockedError
	if !errors.As(err, &blocked) || blocked.Code != "ROLLBACK_SAMPLE_VALIDATION_FAILED" {
		t.Fatalf("expected rollback sample validation block, got %v", err)
	}
	for _, rule := range reloaded.state.Rules {
		if rule.ID == "sys-guardrails" && !rule.Enabled {
			t.Fatal("failed rollback must not modify current rules")
		}
	}

	good, err := reloaded.Rollback("ver-20261201-01", RollbackRequest{Reason: "回退安全基线", Actor: "测试"})
	if err != nil {
		t.Fatalf("valid rollback should pass: %v", err)
	}
	if !good.SampleValidation.Passed || good.RulesApplied != 9 {
		t.Fatalf("unexpected valid rollback result: %+v", good)
	}
}

func TestAPIReadbackAndPublishGate(t *testing.T) {
	svc := newTestService(t)
	server := httptest.NewServer(NewServer(svc).Routes())
	defer server.Close()

	resp, err := http.Get(server.URL + "/")
	if err != nil {
		t.Fatalf("get index: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bytes.Contains(body, []byte("Prompt Policy Studio")) {
		t.Fatalf("index not served: status=%d", resp.StatusCode)
	}

	resp, err = http.Get(server.URL + "/api/conflicts/" + svc.state.CurrentConflicts[0].ID)
	if err != nil {
		t.Fatalf("conflict readback: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	var readback map[string]any
	if err := json.Unmarshal(body, &readback); err != nil {
		t.Fatalf("decode readback: %v", err)
	}
	if readback["source"] != "json-readback" {
		t.Fatalf("expected persisted readback source, got %v", readback["source"])
	}

	resp, err = http.Post(server.URL+"/api/publish", "application/json", bytes.NewBufferString(`{"name":"blocked"}`))
	if err != nil {
		t.Fatalf("publish request: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 publish gate, got %d: %s", resp.StatusCode, body)
	}
	var apiErr struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &apiErr); err != nil {
		t.Fatalf("decode API error: %v", err)
	}
	if apiErr.Error.Code != "UNRESOLVED_CONFLICTS" {
		t.Fatalf("unexpected API error code: %s", apiErr.Error.Code)
	}
}

func TestCompareIncludesHistoricalVersion(t *testing.T) {
	svc := newTestService(t)
	result, err := svc.Compare(CompareRequest{LeftID: "ver-20261203-02", RightID: "draft"})
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	if len(result.RuleDiffs) == 0 {
		t.Fatal("expected rule differences between published version and draft")
	}
	if len(result.AnswerDiffs) != len(svc.state.Samples) {
		t.Fatalf("expected answer diff for every mock sample: %d", len(result.AnswerDiffs))
	}
	if len(result.AddedConflicts) == 0 {
		t.Fatal(fmt.Sprintf("expected conflict additions in comparison: %+v", result))
	}
}
