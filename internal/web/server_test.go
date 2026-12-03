package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"attachrevoke/internal/revoke"
)

func newTestServer(t *testing.T) (*Server, *revoke.Service) {
	t.Helper()
	svc, err := revoke.NewService(t.TempDir(), revoke.SystemClock{})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	if _, err := svc.SeedDemoWorld(); err != nil {
		t.Fatalf("SeedDemoWorld: %v", err)
	}
	srv, err := New(svc)
	if err != nil {
		t.Fatalf("New web server: %v", err)
	}
	return srv, svc
}

func doRequest(t *testing.T, h http.Handler, method, target string, body string, contentType string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body != "" {
		reader = strings.NewReader(body)
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, target, reader)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeJSON[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("解码 JSON 失败: %v; body=%s", err, rec.Body.String())
	}
	return out
}

func TestReferencePageReadableBeforeAndAfterRevocation(t *testing.T) {
	srv, svc := newTestServer(t)
	h := srv.Routes()

	rec := doRequest(t, h, http.MethodGet, "/", "", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "AI 附件引用撤销") {
		t.Fatalf("首页应渲染引用页: code=%d", rec.Code)
	}

	rec = doRequest(t, h, http.MethodGet, "/healthz", "", "")
	if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Fatalf("healthz 异常: code=%d body=%q", rec.Code, rec.Body.String())
	}

	revokeRes, err := svc.RevokeAttachment(revoke.DemoAttachmentID, revoke.RevokeInput{
		Operator: "页面测试员", Reason: "页面测试撤销原因",
	})
	if err != nil {
		t.Fatal(err)
	}

	rec = doRequest(t, h, http.MethodGet, "/references/"+revoke.DemoAttachmentID, "", "")
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("撤销后引用页必须仍可读取: code=%d body=%s", rec.Code, body[:min(500, len(body))])
	}
	for _, want := range []string{
		revoke.DemoAttachmentName, revoke.DemoRefAnswer1, revoke.DemoRefTaskRun,
		revokeRes.Revocation.AuditID, "引用图谱", "完整撤权证据链", "重新授权",
		"延迟清理", "audit.json", "evidence-chain.json", "校验通过",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("引用页缺少内容 %q", want)
		}
	}

	rec = doRequest(t, h, http.MethodGet, "/references/ATT-UNKNOWN", "", "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("未知附件页面应 404，实际 %d", rec.Code)
	}
}

func TestJSONAPIWorkflowRevokeDenyReauthCleanup(t *testing.T) {
	srv, _ := newTestServer(t)
	h := srv.Routes()

	rec := doRequest(t, h, http.MethodPost, "/api/attachments/"+revoke.DemoAttachmentID+"/revoke",
		`{"operator":"API 测试员","reason":"API 撤销原因"}`, "application/json")
	if rec.Code != http.StatusOK {
		t.Fatalf("撤销 API 应 200: %d %s", rec.Code, rec.Body.String())
	}
	rev := decodeJSON[revoke.RevokeResult](t, rec)
	if rev.Revocation == nil || len(rev.Revocation.ReferenceIDs) != 5 || rev.PendingCleanup == nil {
		t.Fatalf("撤销响应异常: %+v", rev)
	}
	auditID := rev.Revocation.AuditID

	rec = doRequest(t, h, http.MethodGet, "/api/attachments/"+revoke.DemoAttachmentID+"/content", "", "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("撤销后内容读取应 403，实际 %d", rec.Code)
	}
	deny := decodeJSON[map[string]any](t, rec)
	if deny["audit_id"] != auditID {
		t.Errorf("403 响应应携带审计标识 %s，实际 %v", auditID, deny["audit_id"])
	}

	rec = doRequest(t, h, http.MethodPost, "/api/references/"+revoke.DemoRefAnswer1+"/reauthorize",
		`{"requested_by":"API 恢复员","hint":"API 提示"}`, "application/json")
	if rec.Code != http.StatusOK {
		t.Fatalf("重新授权 API 应 200: %d %s", rec.Code, rec.Body.String())
	}
	reauth := decodeJSON[revoke.ReauthorizationRecord](t, rec)
	if !strings.Contains(reauth.Reason, revoke.MockIssuer) || !strings.HasPrefix(reauth.MockAuthzID, "MOCK-AUTHZ-") {
		t.Fatalf("mock 理由/授权号异常: %+v", reauth)
	}

	rec = doRequest(t, h, http.MethodGet,
		"/api/attachments/"+revoke.DemoAttachmentID+"/content?ref="+revoke.DemoRefAnswer1, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("恢复引用读取应 200: %d %s", rec.Code, rec.Body.String())
	}
	content := decodeJSON[revoke.Content](t, rec)
	if !strings.Contains(content.Content, revoke.DemoContentSecret) || content.AuthorizedVia != revoke.DemoRefAnswer1 {
		t.Fatal("恢复读取内容或授权经由异常")
	}

	rec = doRequest(t, h, http.MethodGet,
		"/api/attachments/"+revoke.DemoAttachmentID+"/content?ref="+revoke.DemoRefAnswer2, "", "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("未恢复引用应 403，实际 %d", rec.Code)
	}

	rec = doRequest(t, h, http.MethodPost, "/api/tasks/"+revoke.DemoTaskRunning+"/finish", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("任务结束 API 应 200: %d %s", rec.Code, rec.Body.String())
	}
	finish := decodeJSON[revoke.TaskFinishResult](t, rec)
	if len(finish.Cleaned) != 1 || finish.Cleaned[0] != revoke.DemoAttachmentID {
		t.Fatalf("清理结果异常: %+v", finish)
	}

	rec = doRequest(t, h, http.MethodGet,
		"/api/attachments/"+revoke.DemoAttachmentID+"/content?ref="+revoke.DemoRefAnswer1, "", "")
	if rec.Code != http.StatusGone {
		t.Fatalf("清理后应 410，实际 %d", rec.Code)
	}

	rec = doRequest(t, h, http.MethodGet, "/api/evidence/verify", "", "")
	verify := decodeJSON[map[string]any](t, rec)
	if verify["ok"] != true {
		t.Fatalf("证据链校验应 ok: %s", rec.Body.String())
	}
	rec = doRequest(t, h, http.MethodGet, "/api/audit", "", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"audit_markers"`) {
		t.Fatalf("/api/audit 异常: %d", rec.Code)
	}
	rec = doRequest(t, h, http.MethodGet, "/api/pending-cleanups", "", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"cleaned"`) {
		t.Fatalf("/api/pending-cleanups 应含 cleaned 条目: %d", rec.Code)
	}
	rec = doRequest(t, h, http.MethodGet, "/api/references?attachment_id="+revoke.DemoAttachmentID, "", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), revoke.DemoRefSession) {
		t.Fatalf("/api/references 异常: %d", rec.Code)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
