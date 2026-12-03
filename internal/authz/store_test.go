package authz

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStorePersistsOAuthScopesAndReloads(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if _, err := store.AddOAuthGrant(OAuthGrant{
		ID:        "oauth_a",
		UserID:    "u1",
		TenantID:  "t1",
		Provider:  "mail",
		Scopes:    []string{"mail.draft", "mail.send", "mail.send"},
		ExpiresAt: time.Now().UTC().Add(time.Hour),
	}); err != nil {
		t.Fatalf("AddOAuthGrant: %v", err)
	}
	if _, err := store.AddUserGrant(UserGrant{
		ID:            "grant_a",
		UserID:        "u1",
		TenantID:      "t1",
		Action:        "email.send",
		Provider:      "mail",
		OAuthGrantID:  "oauth_a",
		Scopes:        []string{"mail.send"},
		CredentialRef: "cred_a",
	}); err != nil {
		t.Fatalf("AddUserGrant: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	var persisted persistedState
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	if len(persisted.OAuthGrants) != 1 || len(persisted.UserGrants) != 1 {
		t.Fatalf("unexpected persisted counts: %+v", persisted)
	}
	scopes := persisted.OAuthGrants[0].Scopes
	if len(scopes) != 2 || scopes[0] != "mail.draft" || scopes[1] != "mail.send" {
		t.Fatalf("scopes not normalized in JSON: %v", scopes)
	}
	if encoded, _ := json.Marshal(persisted.UserGrants[0]); strings.Contains(string(encoded), testSecret) {
		t.Fatal("state.json contains a secret")
	}

	reloaded, err := NewStore(dir)
	if err != nil {
		t.Fatalf("reload store: %v", err)
	}
	oauth, err := reloaded.GetOAuthGrant("oauth_a")
	if err != nil || oauth.Status != StatusActive {
		t.Fatalf("reloaded oauth = %+v, err = %v", oauth, err)
	}
	grant, err := reloaded.GetUserGrant("grant_a")
	if err != nil || grant.CredentialRef != "cred_a" {
		t.Fatalf("reloaded grant = %+v, err = %v", grant, err)
	}
}

func TestRevocationIsAtomicPersistedAndIdempotent(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if _, err := store.AddOAuthGrant(OAuthGrant{
		ID:        "oauth_r",
		UserID:    "u1",
		TenantID:  "t1",
		Provider:  "mail",
		Scopes:    []string{"mail.send", "mail.draft"},
		ExpiresAt: time.Now().UTC().Add(time.Hour),
	}); err != nil {
		t.Fatalf("AddOAuthGrant: %v", err)
	}
	if _, err := store.AddUserGrant(UserGrant{
		ID:            "grant_r",
		UserID:        "u1",
		TenantID:      "t1",
		Action:        "email.send",
		Provider:      "mail",
		OAuthGrantID:  "oauth_r",
		Scopes:        []string{"mail.send"},
		CredentialRef: "cred_r",
	}); err != nil {
		t.Fatalf("AddUserGrant: %v", err)
	}
	record, err := store.Revoke("grant_r", "security incident", "admin")
	if err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if record.ID == "" || record.Scopes[0] != "mail.draft" || record.Scopes[1] != "mail.send" {
		t.Fatalf("revocation did not snapshot scopes: %+v", record)
	}
	again, err := store.Revoke("grant_r", "repeat", "admin")
	if err != nil {
		t.Fatalf("idempotent Revoke: %v", err)
	}
	if again.ID != record.ID {
		t.Fatalf("idempotent revocation changed id: %s -> %s", record.ID, again.ID)
	}
	grant, _ := store.GetUserGrant("grant_r")
	oauth, _ := store.GetOAuthGrant("oauth_r")
	if grant.Status != StatusRevoked || oauth.Status != StatusRevoked || grant.RevocationID != record.ID {
		t.Fatalf("revocation not applied atomically: grant=%+v oauth=%+v", grant, oauth)
	}

	reloaded, err := NewStore(dir)
	if err != nil {
		t.Fatalf("reload store: %v", err)
	}
	if _, err := reloaded.Authorize(Check{
		GrantID: "grant_r", UserID: "u1", TenantID: "t1", Action: "email.send",
		RequiredScopes: []string{"mail.send"},
	}); !errors.Is(err, ErrRevoked) {
		t.Fatalf("reloaded revoked grant authorized a call: %v", err)
	}
	records := reloaded.Revocations()
	if len(records) != 1 || records[0].Scopes[0] != "mail.draft" {
		t.Fatalf("revocation record not durable: %+v", records)
	}
}

func TestAddUserGrantCannotExceedOAuthScopes(t *testing.T) {
	store, err := NewStore("")
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if _, err := store.AddOAuthGrant(OAuthGrant{
		ID: "oauth_s", UserID: "u1", TenantID: "t1", Provider: "mail",
		Scopes: []string{"mail.draft"}, ExpiresAt: time.Now().UTC().Add(time.Hour),
	}); err != nil {
		t.Fatalf("AddOAuthGrant: %v", err)
	}
	_, err = store.AddUserGrant(UserGrant{
		ID: "grant_s", UserID: "u1", TenantID: "t1", Action: "email.send",
		Provider: "mail", OAuthGrantID: "oauth_s", Scopes: []string{"mail.send"},
		CredentialRef: "cred_s",
	})
	if !errors.Is(err, ErrScope) {
		t.Fatalf("expected ErrScope, got %v", err)
	}
}

func TestVerificationDigestIsDeterministicAndChangesOnRevoke(t *testing.T) {
	h := newHarness(t, MockExecutor{}, nil, nil)
	record, digest, err := h.store.Verification(testGrantID)
	if err != nil {
		t.Fatalf("Verification: %v", err)
	}
	if record.Digest() != digest || len(digest) != 64 {
		t.Fatalf("digest mismatch: %s != %s", record.Digest(), digest)
	}
	again, digestAgain, _ := h.store.Verification(testGrantID)
	if digestAgain != digest || again.Digest() != digest {
		t.Fatal("verification digest is not deterministic")
	}
	if _, err := h.store.Revoke(testGrantID, "test revoke", "admin"); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	revokedRecord, revokedDigest, _ := h.store.Verification(testGrantID)
	if revokedDigest == digest {
		t.Fatal("digest did not change after revocation")
	}
	if revokedRecord.GrantStatus != StatusRevoked || revokedRecord.GrantRevokedAt == "" {
		t.Fatalf("verification record missing revocation: %+v", revokedRecord)
	}
}
