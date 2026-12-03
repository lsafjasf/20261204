package authz

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestInvokeChecksScopesAndDoesNotLeakSecrets(t *testing.T) {
	h := newHarness(t, MockExecutor{}, nil, nil)
	result, err := h.invoke()
	if err != nil {
		t.Fatalf("Invoke: %v", err)
	}
	if result.Output["status"] != "completed" || result.Revoked {
		t.Fatalf("unexpected result: %+v", result)
	}
	if !strings.Contains(result.AuthorizationPage, testGrantID) ||
		!strings.Contains(result.VerificationURL, testGrantID) {
		t.Fatalf("result missing verifiable authorization links: %+v", result)
	}
	encoded, _ := json.Marshal(result)
	if strings.Contains(string(encoded), testSecret) || strings.Contains(string(encoded), testCredRef) {
		t.Fatalf("secret or credential ref leaked in invoke result: %s", encoded)
	}
}

func TestInvokeDeniesMissingOAuthScope(t *testing.T) {
	h := newHarness(t, MockExecutor{}, []string{"mail.draft"}, []string{"mail.draft"})
	_, err := h.invoke()
	if !errors.Is(err, ErrScope) {
		t.Fatalf("expected ErrScope, got %v", err)
	}
	if strings.Contains(err.Error(), "mail.send") == false {
		t.Fatalf("error should identify missing scope: %v", err)
	}
}

func TestInvokeDeniesUserTenantMismatch(t *testing.T) {
	h := newHarness(t, MockExecutor{}, nil, nil)
	_, err := h.service.Invoke(context.Background(), InvokeRequest{
		TenantID: testTenant,
		UserID:   "u2",
		Action:   testAction,
		GrantID:  testGrantID,
	})
	if !errors.Is(err, ErrAuthorization) {
		t.Fatalf("expected ErrAuthorization, got %v", err)
	}
	_, err = h.service.Invoke(context.Background(), InvokeRequest{
		TenantID: "t2",
		UserID:   testUser,
		Action:   testAction,
		GrantID:  testGrantID,
	})
	if !errors.Is(err, ErrAuthorization) {
		t.Fatalf("expected tenant ErrAuthorization, got %v", err)
	}
}

func TestRequestedScopesCannotWidenLeastPrivilege(t *testing.T) {
	h := newHarness(t, MockExecutor{}, nil, nil)
	_, err := h.service.Invoke(context.Background(), InvokeRequest{
		TenantID:        testTenant,
		UserID:          testUser,
		Action:          testAction,
		GrantID:         testGrantID,
		RequestedScopes: []string{"mail.send", "files.read.own"},
	})
	if !errors.Is(err, ErrScope) {
		t.Fatalf("expected ErrScope, got %v", err)
	}
}

func TestRevocationBlocksNewCallsImmediately(t *testing.T) {
	h := newHarness(t, MockExecutor{}, nil, nil)
	if _, err := h.invoke(); err != nil {
		t.Fatalf("pre-revocation Invoke: %v", err)
	}
	record, err := h.service.Revoke(testGrantID, "user requested", "user:u1")
	if err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if record.ID == "" {
		t.Fatal("revocation id missing")
	}
	_, err = h.invoke()
	if !errors.Is(err, ErrRevoked) {
		t.Fatalf("expected ErrRevoked after revocation, got %v", err)
	}
	task, err := h.service.CreateTask(CreateTaskRequest{
		TenantID: testTenant, UserID: testUser, Action: testAction, GrantID: testGrantID,
		Steps: []TaskStepInput{{}, {}},
	})
	if !errors.Is(err, ErrRevoked) {
		t.Fatalf("task creation after revocation = %v, want ErrRevoked", err)
	}
	if task.ID != "" {
		t.Fatal("task should not be created after revocation")
	}
}

func TestInFlightStepFinishesButNextStepIsBlocked(t *testing.T) {
	executor := newBlockingExecutor()
	h := newHarness(t, executor, nil, nil)
	task, err := h.service.CreateTask(CreateTaskRequest{
		TenantID: testTenant, UserID: testUser, Action: testAction, GrantID: testGrantID,
		Steps: []TaskStepInput{{}, {}},
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	type outcome struct {
		result InvokeResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, err := h.service.RunStep(context.Background(), task.ID, 0)
		done <- outcome{result: result, err: err}
	}()
	select {
	case <-executor.started:
	case <-time.After(5 * time.Second):
		t.Fatal("step did not enter execution")
	}
	if _, err := h.service.Revoke(testGrantID, "revoked during run", "admin"); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	close(executor.release)
	first := <-done
	if first.err != nil {
		t.Fatalf("in-flight step should finish: %v", first.err)
	}
	if !first.result.Revoked {
		t.Fatalf("in-flight result should report revocation: %+v", first.result)
	}
	_, err = h.service.RunStep(context.Background(), task.ID, 1)
	if !errors.Is(err, ErrRevoked) {
		t.Fatalf("next step = %v, want ErrRevoked", err)
	}
	state, err := h.service.GetTask(task.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if state.Steps[0].Status != "succeeded" || state.Steps[1].Status != "blocked" {
		t.Fatalf("unexpected step statuses: %+v", state.Steps)
	}
	if state.RevokedAt == nil || state.FinishedAt == nil {
		t.Fatalf("task should record revocation and completion: %+v", state)
	}
}

func TestRevokedBeforeStartBlocksTaskStep(t *testing.T) {
	h := newHarness(t, MockExecutor{}, nil, nil)
	task, err := h.service.CreateTask(CreateTaskRequest{
		TenantID: testTenant, UserID: testUser, Action: testAction, GrantID: testGrantID,
		Steps: []TaskStepInput{{}, {}, {}},
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if _, err := h.service.Revoke(testGrantID, "pre-run revoke", "admin"); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	_, err = h.service.RunStep(context.Background(), task.ID, 0)
	if !errors.Is(err, ErrRevoked) {
		t.Fatalf("RunStep = %v, want ErrRevoked", err)
	}
	state, _ := h.service.GetTask(task.ID)
	if state.Steps[0].Status != "blocked" {
		t.Fatalf("step status = %s, want blocked", state.Steps[0].Status)
	}
}

func TestToolOutputIsRedacted(t *testing.T) {
	h := newHarness(t, staticExecutor{output: map[string]any{
		"raw":     testSecret,
		"encoded": base64.StdEncoding.EncodeToString([]byte(testSecret)),
		"nested":  map[string]any{"deep": testSecret},
	}}, nil, nil)
	result, err := h.invoke()
	if err != nil {
		t.Fatalf("Invoke: %v", err)
	}
	encoded, _ := json.Marshal(result)
	if strings.Contains(string(encoded), testSecret) ||
		strings.Contains(string(encoded), base64.StdEncoding.EncodeToString([]byte(testSecret))) {
		t.Fatalf("secret leaked through tool output: %s", encoded)
	}
	if result.Output["raw"] != "[REDACTED]" {
		t.Fatalf("raw value not redacted: %+v", result.Output)
	}
}

func TestVaultRejectsWrongTupleAndScope(t *testing.T) {
	vault := NewVault()
	if err := vault.Put("cred_x", "u1", "t1", "email.send", "mail", []string{"mail.send"}, testSecret); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if _, err := vault.Resolve("cred_x", "u1", "t2", "email.send", "mail", []string{"mail.send"}); !errors.Is(err, ErrCredential) {
		t.Fatalf("wrong tenant = %v, want ErrCredential", err)
	}
	if _, err := vault.Resolve("cred_x", "u1", "t1", "email.send", "mail", []string{"mail.draft"}); !errors.Is(err, ErrScope) {
		t.Fatalf("wrong scope = %v, want ErrScope", err)
	}
}

func TestModelContextExcludesCredentialMaterial(t *testing.T) {
	h := newHarness(t, MockExecutor{}, nil, nil)
	views, err := h.service.Context(testUser, testTenant)
	if err != nil {
		t.Fatalf("Context: %v", err)
	}
	encoded, _ := json.Marshal(views)
	for _, forbidden := range []string{testSecret, testCredRef, "credential_ref"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("model context contains %q: %s", forbidden, encoded)
		}
	}
	if len(views) != 1 || views[0].Status != StatusActive {
		t.Fatalf("unexpected views: %+v", views)
	}
}

type leakyErrorExecutor struct{}

func (leakyErrorExecutor) Execute(ctx context.Context, req ExecutionRequest) (map[string]any, error) {
	return nil, errors.New("upstream failed with " + testSecret)
}

func TestExecutorErrorsAreRedacted(t *testing.T) {
	h := newHarness(t, leakyErrorExecutor{}, nil, nil)
	_, err := h.invoke()
	if err == nil {
		t.Fatal("expected executor error")
	}
	if strings.Contains(err.Error(), testSecret) {
		t.Fatalf("executor error leaked secret: %v", err)
	}
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("executor error was not redacted: %v", err)
	}
}
