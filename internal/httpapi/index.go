package httpapi

var indexHTML = []byte(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Tool authorization service</title>
<style>
body{font-family:system-ui,sans-serif;max-width:820px;margin:2rem auto;padding:0 1rem;color:#17202a}
h1{font-size:1.55rem}
table{width:100%;border-collapse:collapse}
td,th{padding:.45rem;border-bottom:1px solid #d5dbdb;text-align:left}
code{font-size:.9rem}
.muted{color:#5d6d7e}
</style>
</head>
<body>
<h1>Tool authorization service</h1>
<p class="muted">Go 1.24 standard library service. Checks user, tenant, action, OAuth scopes, and user authorization before every tool call. Credentials stay in an in-memory vault and are never returned in model context.</p>
<table>
<tr><th>Endpoint</th><th>Purpose</th></tr>
<tr><td><code>GET /v1/least-privilege?action=email.send</code></td><td>Local mock minimum-scope suggestion</td></tr>
<tr><td><code>GET /v1/context/grants?user_id=u1&amp;tenant_id=t1</code></td><td>Credential-free grant metadata for model context</td></tr>
<tr><td><code>POST /v1/tools/invoke</code></td><td>Pre-call checks, then tool execution</td></tr>
<tr><td><code>POST /v1/tasks</code></td><td>Create a pre-approved step plan</td></tr>
<tr><td><code>POST /v1/tasks/{id}/steps/{n}/run</code></td><td>Run one pre-approved step</td></tr>
<tr><td><code>GET /auth/authorize?grant_id=...</code></td><td>Digest-verifiable authorization page and self-revocation</td></tr>
<tr><td><code>GET /auth/verify?grant_id=...</code></td><td>Verification record and SHA-256 digest</td></tr>
<tr><td><code>POST /v1/admin/revocations</code></td><td>Bearer-token revocation endpoint</td></tr>
</table>
<p class="muted">State is persisted atomically to <code>state.json</code>. Revocations include a snapshot of the OAuth scopes in force at revocation time.</p>
</body>
</html>`)
