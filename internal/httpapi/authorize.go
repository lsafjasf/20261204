package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"authzservice/internal/authz"
)

type authorizePageData struct {
	Record        authz.VerificationRecord
	Digest        string
	CSRF          string
	VerifyURL     string
	Revoked       bool
	RevokedNotice bool
}

var authorizeTemplate = template.Must(template.New("authorize").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Authorization verification</title>
<style>
body{font-family:system-ui,sans-serif;max-width:760px;margin:2rem auto;padding:0 1rem;color:#17202a}
h1{font-size:1.5rem;margin-bottom:.25rem}
.muted{color:#5d6d7e}
.card{border:1px solid #d5dbdb;border-radius:10px;padding:1rem;margin:1rem 0}
.ok{background:#eafaf1;border-color:#a9dfbf}
.revoked{background:#fdedec;border-color:#f5b7b1}
table{width:100%;border-collapse:collapse}
td{padding:.35rem 0;vertical-align:top}
td:first-child{width:34%;color:#5d6d7e}
code{word-break:break-all;font-size:.85rem}
form{margin-top:1rem}
textarea{width:100%;min-height:4rem;box-sizing:border-box}
button{background:#1f618d;color:#fff;border:0;border-radius:6px;padding:.6rem 1rem;cursor:pointer}
.notice{font-weight:600}
</style>
</head>
<body>
<h1>Authorization verification</h1>
<p class="muted">This page is backed by a digest-verifiable authorization record. Revocation takes effect immediately for calls that have not started; an in-flight approved step may finish.</p>
{{if .RevokedNotice}}<div class="card revoked"><span class="notice">Revocation recorded.</span> This grant and its OAuth scopes are no longer active.</div>{{end}}
<div class="card {{if .Revoked}}revoked{{else}}ok{{end}}">
<table>
<tr><td>User</td><td>{{.Record.UserID}}</td></tr>
<tr><td>Tenant</td><td>{{.Record.TenantID}}</td></tr>
<tr><td>Action</td><td>{{.Record.Action}}</td></tr>
<tr><td>Provider</td><td>{{.Record.Provider}}</td></tr>
<tr><td>Grant / OAuth</td><td><code>{{.Record.GrantID}}</code><br><code>{{.Record.OAuthGrantID}}</code></td></tr>
<tr><td>Grant scopes</td><td><code>{{range .Record.GrantScopes}}{{.}} {{end}}</code></td></tr>
<tr><td>OAuth scopes</td><td><code>{{range .Record.OAuthScopes}}{{.}} {{end}}</code></td></tr>
<tr><td>Status</td><td>{{.Record.GrantStatus}} / {{.Record.OAuthStatus}}</td></tr>
<tr><td>OAuth expiry</td><td>{{.Record.OAuthExpiresAt}}</td></tr>
<tr><td>Revocation</td><td>{{if .Record.RevocationID}}{{.Record.RevocationID}} at {{.Record.GrantRevokedAt}}{{else}}none{{end}}</td></tr>
<tr><td>Record digest</td><td><code>{{.Digest}}</code></td></tr>
</table>
<p><a href="{{.VerifyURL}}">Open verification JSON</a></p>
<p class="muted">Independent check: SHA-256 the canonical JSON verification record at that URL and compare to the digest above. Scope arrays are sorted lexicographically.</p>
</div>
{{if not .Revoked}}
<div class="card">
<h2>Revoke this authorization</h2>
<p class="muted">Revokes the user grant and OAuth scopes. The revocation record and scope snapshot are written to the JSON state store before this response returns.</p>
<form method="post" action="/auth/revoke">
<input type="hidden" name="grant_id" value="{{.Record.GrantID}}">
<input type="hidden" name="csrf" value="{{.CSRF}}">
<label for="reason">Reason</label>
<textarea id="reason" name="reason" maxlength="200">User revoked from authorization page</textarea>
<p><button type="submit">Revoke authorization</button></p>
</form>
</div>
{{end}}
</body>
</html>`))

func (s *Server) handleAuthorizePage(w http.ResponseWriter, r *http.Request) {
	grantID := r.URL.Query().Get("grant_id")
	record, digest, err := s.svc.Verification(grantID)
	if err != nil {
		s.problem(w, r, statusFor(err), codeFor(err), err)
		return
	}
	data := authorizePageData{
		Record:        record,
		Digest:        digest,
		CSRF:          s.csrfToken(grantID),
		VerifyURL:     "/auth/verify?grant_id=" + url.QueryEscape(grantID),
		Revoked:       record.GrantStatus == authz.StatusRevoked || record.OAuthStatus == authz.StatusRevoked,
		RevokedNotice: r.URL.Query().Get("revoked") == "1",
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if err := authorizeTemplate.Execute(w, data); err != nil {
		s.logger.Error("render_authorize_page", "error", err)
	}
}

func (s *Server) handleVerify(w http.ResponseWriter, r *http.Request) {
	grantID := r.URL.Query().Get("grant_id")
	record, digest, err := s.svc.Verification(grantID)
	if err != nil {
		s.problem(w, r, statusFor(err), codeFor(err), err)
		return
	}
	response := map[string]any{
		"grant_id":            record.GrantID,
		"digest_algorithm":    "sha256(canonical-json)",
		"digest":              digest,
		"verification_record": record,
	}
	if provided := r.URL.Query().Get("digest"); provided != "" {
		response["provided_digest"] = provided
		response["matches"] = hmac.Equal([]byte(provided), []byte(digest))
	}
	s.writeJSON(w, http.StatusOK, response)
}

func (s *Server) handleSelfRevoke(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		s.problem(w, r, http.StatusBadRequest, "invalid_form", fmt.Errorf("%w: form", authz.ErrValidation))
		return
	}
	grantID := r.PostForm.Get("grant_id")
	if !s.verifyCSRF(grantID, r.PostForm.Get("csrf")) {
		s.problem(w, r, http.StatusForbidden, "invalid_csrf",
			fmt.Errorf("%w: invalid or expired consent token", authz.ErrForbidden))
		return
	}
	grant, err := s.svc.Store().GetUserGrant(grantID)
	if err != nil {
		s.problem(w, r, statusFor(err), codeFor(err), err)
		return
	}
	reason := strings.TrimSpace(r.PostForm.Get("reason"))
	if reason == "" {
		reason = "user revoked from authorization page"
	}
	if _, err := s.svc.Revoke(grantID, reason, "user:"+grant.UserID); err != nil {
		s.problem(w, r, statusFor(err), codeFor(err), err)
		return
	}
	http.Redirect(w, r, "/auth/authorize?grant_id="+url.QueryEscape(grantID)+"&revoked=1", http.StatusSeeOther)
}

func (s *Server) csrfToken(grantID string) string {
	expires := time.Now().Add(30 * time.Minute).Unix()
	expiresText := strconv.FormatInt(expires, 10)
	mac := hmac.New(sha256.New, s.csrfKey)
	mac.Write([]byte(grantID))
	mac.Write([]byte("|"))
	mac.Write([]byte(expiresText))
	return expiresText + "." + hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) verifyCSRF(grantID, token string) bool {
	expiresText, signature, ok := strings.Cut(token, ".")
	if !ok {
		return false
	}
	expires, err := strconv.ParseInt(expiresText, 10, 64)
	if err != nil || time.Now().Unix() > expires {
		return false
	}
	mac := hmac.New(sha256.New, s.csrfKey)
	mac.Write([]byte(grantID))
	mac.Write([]byte("|"))
	mac.Write([]byte(expiresText))
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(signature), []byte(expected))
}
