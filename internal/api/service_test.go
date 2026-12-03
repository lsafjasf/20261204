package api

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"privacygate/internal/audit"
	"privacygate/internal/cache"
	"privacygate/internal/llm"
	"privacygate/internal/model"
	"privacygate/internal/policy"
)

const testPolicies = `[
  {
    "id": "general-chat", "version": 1,
    "models": ["chat-model", "*"], "purposes": ["general", "*"], "priority": 10,
    "updatedAt": "2026-12-01T00:00:00Z",
    "fields": [
      {"fieldPath": "user.phone", "mode": "partial", "required": true},
      {"fieldPath": "user.idCard", "mode": "block", "required": false}
    ],
    "patterns": [
      {"name": "phone", "regex": "1[3-9]\\d{9}", "mode": "partial"},
      {"name": "email", "regex": "[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\\.[a-zA-Z]{2,}", "mode": "redact"}
    ]
  }
]`

const testMock = `{
  "fallback": "default",
  "responses": [
    {"model": "chat-model", "purpose": "general",
     "content": "回复：致电 13812345678 或发邮件 bob@example.com"}
  ]
}`

func setup(t *testing.T) (*Service, *audit.Logger, string, string) {
	t.Helper()
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "policies.json")
	mockPath := filepath.Join(dir, "mock.json")
	mustWrite(t, policyPath, testPolicies)
	mustWrite(t, mockPath, testMock)

	store, err := policy.NewStore(policyPath)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	client, err := llm.NewClient(mockPath)
	if err != nil {
		t.Fatalf("llm: %v", err)
	}
	cacheStore, err := cache.New(filepath.Join(dir, "cache"))
	if err != nil {
		t.Fatalf("cache: %v", err)
	}
	auditLog, err := audit.New(filepath.Join(dir, "audit.jsonl"))
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	return NewService(store, client, cacheStore, auditLog), auditLog, policyPath, dir
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func goodRequest() model.ChatRequest {
	return model.ChatRequest{
		Model: "chat-model", Purpose: "general",
		Messages: []model.Message{{Role: "user", Content: "你好"}},
		Fields: map[string]any{
			"user": map[string]any{"phone": "13812345678"},
		},
	}
}

func TestChatMasksRequestAndRescansResponse(t *testing.T) {
	svc, auditLog, _, _ := setup(t)
	resp, err := svc.Chat(goodRequest())
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	if strings.Contains(resp.Content, "13812345678") {
		t.Fatalf("response phone not masked: %s", resp.Content)
	}
	if strings.Contains(resp.Content, "bob@example.com") {
		t.Fatalf("response email not redacted: %s", resp.Content)
	}
	if !resp.RequestReport.OK || !resp.ResponseReport.OK {
		t.Fatalf("both reports should be ok: %+v", resp)
	}
	if resp.PolicySnapshot.PolicyID != "general-chat" || resp.PolicySnapshot.Version != 1 {
		t.Fatalf("unexpected snapshot: %+v", resp.PolicySnapshot)
	}

	records, err := auditLog.ReadAll()
	if err != nil || len(records) != 1 {
		t.Fatalf("expected 1 audit record, got %d err=%v", len(records), err)
	}
	if records[0].PolicySnapshot.Version != 1 || len(records[0].RequestReport.Hits) == 0 {
		t.Fatalf("audit record missing snapshot/hits: %+v", records[0])
	}
}

func TestChatSanitizationFailureStopsInvocation(t *testing.T) {
	svc, auditLog, _, _ := setup(t)
	req := goodRequest()
	req.Fields["user"].(map[string]any)["idCard"] = "11010119900307123X"

	_, err := svc.Chat(req)
	if !errors.Is(err, ErrSanitizationFailed) {
		t.Fatalf("expected ErrSanitizationFailed, got %v", err)
	}
	records, _ := auditLog.ReadAll()
	if len(records) != 1 || !records[0].Stopped || records[0].Stage != "request" {
		t.Fatalf("expected one stopped request audit, got %+v", records)
	}
}

func TestChatCacheHitOnSecondIdenticalCall(t *testing.T) {
	svc, _, _, _ := setup(t)
	first, err := svc.Chat(goodRequest())
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	second, err := svc.Chat(goodRequest())
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if !second.CacheHit || second.CacheKey != first.CacheKey {
		t.Fatalf("second call should be a cache hit: first=%+v second=%+v", first, second)
	}
}

func TestUpgradePoliciesClearsOldCache(t *testing.T) {
	svc, _, policyPath, _ := setup(t)
	if _, err := svc.Chat(goodRequest()); err != nil {
		t.Fatalf("seed chat: %v", err)
	}

	upgraded := strings.Replace(testPolicies, `"version": 1`, `"version": 2`, 1)
	mustWrite(t, policyPath, upgraded)

	result, err := svc.UpgradePolicies()
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	if len(result.ChangedPolicies) != 1 || result.CacheEntriesRemoved != 1 {
		t.Fatalf("expected one changed policy and one cache removal, got %+v", result)
	}

	resp, err := svc.Chat(goodRequest())
	if err != nil {
		t.Fatalf("post-upgrade chat: %v", err)
	}
	if resp.CacheHit {
		t.Fatalf("old cache must be invalidated after strategy version change")
	}
	if resp.PolicySnapshot.Version != 2 {
		t.Fatalf("expected version 2 snapshot, got %+v", resp.PolicySnapshot)
	}
}

func TestPreviewNeverCallsModel(t *testing.T) {
	svc, auditLog, _, _ := setup(t)
	payload, report, err := svc.Preview(goodRequest())
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if !report.OK {
		t.Fatalf("preview report should pass: %+v", report)
	}
	if payload["user"].(map[string]any)["phone"] == "13812345678" {
		t.Fatalf("preview payload must be masked")
	}
	records, _ := auditLog.ReadAll()
	if len(records) != 0 {
		t.Fatalf("preview must not write audit or call the model, got %d records", len(records))
	}
}
