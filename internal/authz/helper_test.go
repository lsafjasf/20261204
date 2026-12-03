package authz

import (
	"context"
	"sync"
	"testing"
	"time"

	"authzservice/internal/leastprivilege"
)

const (
	testUser      = "u1"
	testTenant    = "t1"
	testAction    = "email.send"
	testProvider  = "mail"
	testOAuthID   = "oauth_test_1"
	testGrantID   = "grant_test_1"
	testCredRef   = "cred_test_1"
	testSecret    = "test-secret-value-9f3a"
	testSecondary = "second-secret-value-77c1"
)

type harness struct {
	service *Service
	store   *Store
	vault   *Vault
	dir     string
}

func newHarness(t *testing.T, executor Executor, oauthScopes, grantScopes []string) harness {
	t.Helper()
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	vault := NewVault()
	catalog, err := leastprivilege.New()
	if err != nil {
		t.Fatalf("leastprivilege.New: %v", err)
	}
	service := NewService(store, vault, catalog, executor, nil)
	if oauthScopes == nil {
		oauthScopes = []string{"mail.send", "mail.draft"}
	}
	if grantScopes == nil {
		grantScopes = []string{"mail.send"}
	}
	if _, err := store.AddOAuthGrant(OAuthGrant{
		ID:        testOAuthID,
		UserID:    testUser,
		TenantID:  testTenant,
		Provider:  testProvider,
		Scopes:    oauthScopes,
		ExpiresAt: time.Now().UTC().Add(24 * time.Hour),
	}); err != nil {
		t.Fatalf("AddOAuthGrant: %v", err)
	}
	if _, err := store.AddUserGrant(UserGrant{
		ID:            testGrantID,
		UserID:        testUser,
		TenantID:      testTenant,
		Action:        testAction,
		Provider:      testProvider,
		OAuthGrantID:  testOAuthID,
		Scopes:        grantScopes,
		CredentialRef: testCredRef,
	}); err != nil {
		t.Fatalf("AddUserGrant: %v", err)
	}
	if err := vault.Put(testCredRef, testUser, testTenant, testAction, testProvider, oauthScopes, testSecret); err != nil {
		t.Fatalf("Vault.Put: %v", err)
	}
	return harness{service: service, store: store, vault: vault, dir: dir}
}

func (h harness) invoke() (InvokeResult, error) {
	return h.service.Invoke(context.Background(), InvokeRequest{
		TenantID: testTenant,
		UserID:   testUser,
		Action:   testAction,
		GrantID:  testGrantID,
	})
}

type blockingExecutor struct {
	once    sync.Once
	started chan struct{}
	release chan struct{}
}

func newBlockingExecutor() *blockingExecutor {
	return &blockingExecutor{started: make(chan struct{}), release: make(chan struct{})}
}

func (b *blockingExecutor) Execute(ctx context.Context, req ExecutionRequest) (map[string]any, error) {
	b.once.Do(func() { close(b.started) })
	select {
	case <-b.release:
		return map[string]any{"status": "completed", "action": req.Action}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

type staticExecutor struct {
	output map[string]any
}

func (s staticExecutor) Execute(ctx context.Context, req ExecutionRequest) (map[string]any, error) {
	return s.output, nil
}
