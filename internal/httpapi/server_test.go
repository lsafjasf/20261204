package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"authzservice/internal/authz"
	"authzservice/internal/httpapi"
	"authzservice/internal/leastprivilege"
)

const (
	httpSecret   = "http-test-secret-a81f"
	httpUser     = "u1"
	httpTenant   = "t1"
	httpGrantID  = "grant_http_1"
	httpOAuthID  = "oauth_http_1"
	httpAdminTok = "test-admin-token"
)

func newTestAPI(t *testing.T) (*httptest.Server, *authz.Service, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := authz.NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	vault := authz.NewVault()
	catalog, err := leastprivilege.New()
	if err != nil {
		t.Fatalf("leastprivilege.New: %v", err)
	}
	service := authz.NewService(store, vault, catalog, authz.MockExecutor{}, nil)
	if _, err := store.AddOAuthGrant(authz.OAuthGrant{
		ID: httpOAuthID, UserID: httpUser, TenantID: httpTenant, Provider: "mail",
		Scopes: []string{"mail.send", "mail.draft"}, ExpiresAt: time.Now().UTC().Add(time.Hour),
	}); err != nil {
		t.Fatalf("AddOAuthGrant: %v", err)
	}
	if _, err := store.AddUserGrant(authz.UserGrant{
		ID: httpGrantID, UserID: httpUser, TenantID: httpTenant, Action: "email.send",
		Provider: "mail", OAuthGrantID: httpOAuthID, Scopes: []string{"mail.send"},
		CredentialRef: "cred_http_1",
	}); err != nil {
		t.Fatalf("AddUserGrant: %v", err)
	}
	if err := vault.Put("cred_http_1", httpUser, httpTenant, "email.send", "mail",
		[]string{"mail.send"}, httpSecret); err != nil {
		t.Fatalf("Vault.Put: %v", err)
	}
	handler, err := httpapi.New(service, httpAdminTok, nil)
	if err != nil {
		t.Fatalf("httpapi.New: %v", err)
	}
	server := httptest.NewServer(handler.Handler())
	t.Cleanup(server.Close)
	return server, service, dir
}

func doJSON(t *testing.T, method, endpoint string, body any, headers map[string]string) *http.Response {
	t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(method, endpoint, reader)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, endpoint, err)
	}
	return resp
}

func readJSON[T any](t *testing.T, resp *http.Response) T {
	t.Helper()
	defer resp.Body.Close()
	var value T
	if err := json.NewDecoder(resp.Body).Decode(&value); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return value
}

func invokeBody() map[string]any {
	return map[string]any{
		"tenant_id": httpTenant,
		"user_id":   httpUser,
		"action":    "email.send",
		"grant_id":  httpGrantID,
	}
}

func TestLeastPrivilegeAndContextEndpoints(t *testing.T) {
	server, _, _ := newTestAPI(t)
	resp := doJSON(t, http.MethodGet, server.URL+"/v1/least-privilege?action=email.send", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("least privilege status = %d", resp.StatusCode)
	}
	suggestion := readJSON[suggestionResponse](t, resp)
	if suggestion.Source != "local_mock" || suggestion.LeastPrivilege.Provider != "mail" ||
		len(suggestion.LeastPrivilege.Scopes) != 1 || suggestion.LeastPrivilege.Scopes[0] != "mail.send" {
		t.Fatalf("unexpected suggestion: %+v", suggestion)
	}

	resp = doJSON(t, http.MethodGet,
		server.URL+"/v1/context/grants?user_id="+httpUser+"&tenant_id="+httpTenant, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("context status = %d", resp.StatusCode)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	for _, forbidden := range []string{httpSecret, "cred_http_1", "credential_ref"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("context leaked %q: %s", forbidden, raw)
		}
	}
	if !strings.Contains(string(raw), "grant_http_1") {
		t.Fatalf("context missing grant metadata: %s", raw)
	}
}

type suggestionResponse struct {
	Source         string `json:"source"`
	LeastPrivilege struct {
		Provider string   `json:"provider"`
		Scopes   []string `json:"scopes"`
	} `json:"least_privilege"`
}

type verifyResponse struct {
	GrantID            string                   `json:"grant_id"`
	DigestAlgorithm    string                   `json:"digest_algorithm"`
	Digest             string                   `json:"digest"`
	VerificationRecord authz.VerificationRecord `json:"verification_record"`
	Matches            *bool                    `json:"matches,omitempty"`
}

type errorResponse struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

var csrfPattern = regexp.MustCompile(`name="csrf" value="([^"]+)"`)

func TestAuthorizationPageIsVerifiable(t *testing.T) {
	server, _, _ := newTestAPI(t)
	resp := doJSON(t, http.MethodGet, server.URL+"/auth/authorize?grant_id="+httpGrantID, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("authorize page status = %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	verify := readJSON[verifyResponse](t,
		mustGet(t, server.URL+"/auth/verify?grant_id="+httpGrantID))
	if verify.DigestAlgorithm != "sha256(canonical-json)" || len(verify.Digest) != 64 {
		t.Fatalf("bad verification metadata: %+v", verify)
	}
	if computed := verify.VerificationRecord.Digest(); computed != verify.Digest {
		t.Fatalf("digest not reproducible: %s != %s", computed, verify.Digest)
	}
	if !strings.Contains(string(body), verify.Digest) {
		t.Fatal("authorization page does not display the verification digest")
	}
	for _, expected := range []string{httpUser, httpTenant, "mail.send", "Revoke authorization"} {
		if !strings.Contains(string(body), expected) {
			t.Fatalf("authorization page missing %q", expected)
		}
	}
	if !csrfPattern.Match(body) {
		t.Fatal("authorization page missing CSRF token")
	}
}

func TestVerificationDigestMismatchIsReported(t *testing.T) {
	server, _, _ := newTestAPI(t)
	verify := readJSON[verifyResponse](t,
		mustGet(t, server.URL+"/auth/verify?grant_id="+httpGrantID+"&digest=deadbeef"))
	if verify.Matches == nil || *verify.Matches {
		t.Fatalf("tampered digest should not match: %+v", verify.Matches)
	}
	good := readJSON[verifyResponse](t,
		mustGet(t, server.URL+"/auth/verify?grant_id="+httpGrantID+"&digest="+url.QueryEscape(verify.Digest)))
	if good.Matches == nil || !*good.Matches {
		t.Fatalf("correct digest should match: %+v", good.Matches)
	}
}

func mustGet(t *testing.T, endpoint string) *http.Response {
	t.Helper()
	resp, err := http.Get(endpoint)
	if err != nil {
		t.Fatalf("GET %s: %v", endpoint, err)
	}
	return resp
}

func TestInvokeThenAdminRevocationBlocksNewCalls(t *testing.T) {
	server, _, dir := newTestAPI(t)
	resp := doJSON(t, http.MethodPost, server.URL+"/v1/tools/invoke", invokeBody(), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("invoke status = %d", resp.StatusCode)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if strings.Contains(string(raw), httpSecret) || strings.Contains(string(raw), "cred_http_1") {
		t.Fatalf("invoke response leaked credential material: %s", raw)
	}

	resp = doJSON(t, http.MethodPost, server.URL+"/v1/admin/revocations",
		map[string]string{"grant_id": httpGrantID, "reason": "admin revoked"}, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated revoke status = %d, want 401", resp.StatusCode)
	}
	resp.Body.Close()

	resp = doJSON(t, http.MethodPost, server.URL+"/v1/admin/revocations",
		map[string]string{"grant_id": httpGrantID, "reason": "admin revoked"},
		map[string]string{"Authorization": "Bearer " + httpAdminTok})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin revoke status = %d", resp.StatusCode)
	}
	revocation := readJSON[authz.Revocation](t, resp)
	if revocation.ID == "" || len(revocation.Scopes) != 2 || revocation.Scopes[0] != "mail.draft" {
		t.Fatalf("bad revocation record: %+v", revocation)
	}

	resp = doJSON(t, http.MethodPost, server.URL+"/v1/tools/invoke", invokeBody(), nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("post-revoke invoke status = %d, want 403", resp.StatusCode)
	}
	problem := readJSON[errorResponse](t, resp)
	if problem.Error.Code != "authorization_revoked" {
		t.Fatalf("post-revoke error code = %q", problem.Error.Code)
	}

	stateData, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	var persisted struct {
		OAuthGrants []authz.OAuthGrant `json:"oauth_grants"`
		UserGrants  []authz.UserGrant  `json:"user_grants"`
		Revocations []authz.Revocation `json:"revocations"`
	}
	if err := json.Unmarshal(stateData, &persisted); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	if len(persisted.Revocations) != 1 || persisted.OAuthGrants[0].Status != authz.StatusRevoked ||
		persisted.UserGrants[0].Status != authz.StatusRevoked {
		t.Fatalf("revocation not persisted atomically: %+v", persisted)
	}
	if strings.Contains(string(stateData), httpSecret) {
		t.Fatal("state.json contains the credential secret")
	}
}

func TestSelfServiceRevocationFromAuthorizationPage(t *testing.T) {
	server, _, _ := newTestAPI(t)
	resp := mustGet(t, server.URL+"/auth/authorize?grant_id="+httpGrantID)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	match := csrfPattern.FindSubmatch(body)
	if len(match) != 2 {
		t.Fatal("csrf token not found")
	}
	csrf := string(match[1])

	client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	form := url.Values{
		"grant_id": {httpGrantID},
		"csrf":     {csrf},
		"reason":   {"user revoked from page"},
	}
	resp, err := client.PostForm(server.URL+"/auth/revoke", form)
	if err != nil {
		t.Fatalf("post revoke: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("self revoke status = %d, want 303", resp.StatusCode)
	}
	if location := resp.Header.Get("Location"); !strings.Contains(location, "revoked=1") {
		t.Fatalf("redirect location = %q", location)
	}

	resp = mustGet(t, server.URL+"/auth/authorize?grant_id="+httpGrantID+"&revoked=1")
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), "Revocation recorded") {
		t.Fatal("revoked page did not confirm the revocation")
	}
	resp = doJSON(t, http.MethodPost, server.URL+"/v1/tools/invoke", invokeBody(), nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("invoke after self-revoke status = %d, want 403", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestInvalidTrailingJSONRejected(t *testing.T) {
	server, _, _ := newTestAPI(t)
	body := strings.NewReader(`{"tenant_id":"t1"} {}`)
	req, err := http.NewRequest(http.MethodPost, server.URL+"/v1/tools/invoke", body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("trailing JSON status = %d, want 400", resp.StatusCode)
	}
}

func TestTaskEndpointsRunApprovedSteps(t *testing.T) {
	server, _, _ := newTestAPI(t)
	resp := doJSON(t, http.MethodPost, server.URL+"/v1/tasks", map[string]any{
		"tenant_id": httpTenant,
		"user_id":   httpUser,
		"action":    "email.send",
		"grant_id":  httpGrantID,
		"steps":     []map[string]any{{}, {}},
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create task status = %d", resp.StatusCode)
	}
	task := readJSON[authz.Task](t, resp)
	for index := 0; index < 2; index++ {
		resp = doJSON(t, http.MethodPost,
			server.URL+"/v1/tasks/"+task.ID+"/steps/"+strconv.Itoa(index)+"/run", nil, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("run step %d status = %d", index, resp.StatusCode)
		}
		resp.Body.Close()
	}
	final := readJSON[authz.Task](t, mustGet(t, server.URL+"/v1/tasks/"+task.ID))
	if final.Steps[0].Status != "succeeded" || final.Steps[1].Status != "succeeded" {
		t.Fatalf("unexpected final task: %+v", final)
	}
}
