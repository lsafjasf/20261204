package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"privacygate/internal/audit"
	"privacygate/internal/cache"
	"privacygate/internal/llm"
	"privacygate/internal/policy"
)

func TestPreviewEndpointMasksAndAllowsSend(t *testing.T) {
	svc, _, _, _ := setup(t)
	handler := NewHandler(svc)

	body := `{"model":"chat-model","purpose":"general","messages":[{"role":"user","content":"call 13812345678"}],"fields":{"user":{"phone":"13812345678"}}}`
	req := httptest.NewRequest(http.MethodPost, "/v1/preview", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp["wouldCallModel"] != true {
		t.Fatalf("expected wouldCallModel=true, body=%s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "13812345678") {
		t.Fatalf("preview leaked raw phone: %s", rec.Body.String())
	}
}

func TestChatEndpointReturns422WhenSanitizationFails(t *testing.T) {
	svc, _, _, _ := setup(t)
	handler := NewHandler(svc)

	body := `{"model":"chat-model","purpose":"general","messages":[],"fields":{"user":{"phone":"13812345678","idCard":"11010119900307123X"}}}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "sanitization failed") {
		t.Fatalf("expected sanitization failure message, got %s", rec.Body.String())
	}
}

func TestUnknownModelReturns404(t *testing.T) {
	dir := t.TempDir()
	scopedPolicies := `[{
	  "id": "scoped", "version": 1,
	  "models": ["chat-model"], "purposes": ["general"],
	  "fields": [{"fieldPath": "user.phone", "mode": "partial", "required": true}],
	  "patterns": []
	}]`
	mustWrite(t, filepath.Join(dir, "policies.json"), scopedPolicies)
	mustWrite(t, filepath.Join(dir, "mock.json"), testMock)
	store, err := policy.NewStore(filepath.Join(dir, "policies.json"))
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	client, _ := llm.NewClient(filepath.Join(dir, "mock.json"))
	cacheStore, _ := cache.New(filepath.Join(dir, "cache"))
	auditLog, _ := audit.New(filepath.Join(dir, "audit.jsonl"))
	svc := NewService(store, client, cacheStore, auditLog)
	handler := NewHandler(svc)

	body := `{"model":"unknown","purpose":"unknown","messages":[],"fields":{}}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unmatched policy, got %d", rec.Code)
	}
}
