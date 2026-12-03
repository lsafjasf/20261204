package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"escalation/internal/escalation"
)

func newTestServer(t *testing.T) (*Server, *escalation.Service, *escalation.MockAuthority) {
	t.Helper()
	audit, err := escalation.NewAuditStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewAuditStore: %v", err)
	}
	auth := escalation.NewMockAuthority(escalation.SystemClock{})
	svc := escalation.NewService(auth, audit, nil)
	srv, err := New(svc)
	if err != nil {
		t.Fatalf("New server: %v", err)
	}
	return srv, svc, auth
}

func submitDemoRequest(t *testing.T, svc *escalation.Service) *escalation.EscalationRequest {
	t.Helper()
	spec := escalation.DemoSpec()
	req, _, err := svc.Submit(escalation.SubmitInput{
		TaskID:          "TASK-WEB-1",
		AgentID:         "brief-agent",
		Action:          spec.Action,
		Scope:           spec.Scope(),
		MinDurationText: spec.DurationText,
		Reason:          escalation.DemoFirstReason,
		Source:          "test",
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	return req
}

func serve(t *testing.T, srv *Server, method, target string, body string, contentType string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != "" {
		reader = bytes.NewReader([]byte(body))
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, target, reader)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)
	return rec
}

func TestHealthz(t *testing.T) {
	srv, _, _ := newTestServer(t)
	rec := serve(t, srv, http.MethodGet, "/healthz", "", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "ok") {
		t.Fatalf("healthz 异常: code=%d body=%q", rec.Code, rec.Body.String())
	}
}

func TestIndexRendersApprovalPage(t *testing.T) {
	srv, svc, _ := newTestServer(t)
	req := submitDemoRequest(t, svc)

	rec := serve(t, srv, http.MethodGet, "/", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / => %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"智能体提权审批台",
		req.ID,
		escalation.DemoActionID,
		escalation.DemoTemplateURI,
		escalation.DemoTokenURI,
		"10m",
		escalation.DemoFirstReason,
		`action="/requests/` + req.ID + `/approve"`,
		`formaction="/requests/` + req.ID + `/reject"`,
		"批准",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("审批页缺少内容 %q", want)
		}
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("Content-Type 错误: %s", ct)
	}
}

func TestAPIApproveThroughPagePath(t *testing.T) {
	srv, svc, auth := newTestServer(t)
	req := submitDemoRequest(t, svc)

	payload := `{"decided_by":"页面审批员","note":"同意最小范围"}`
	rec := serve(t, srv, http.MethodPost, "/api/requests/"+req.ID+"/approve", payload, "application/json")
	if rec.Code != http.StatusOK {
		t.Fatalf("approve API => %d body=%s", rec.Code, rec.Body.String())
	}
	var approved escalation.EscalationRequest
	if err := json.Unmarshal(rec.Body.Bytes(), &approved); err != nil {
		t.Fatalf("响应不是合法 JSON: %v", err)
	}
	if approved.Status != escalation.StatusApproved || approved.GrantID == "" {
		t.Fatalf("批准响应错误: %+v", approved)
	}
	if approved.Decision == nil || approved.Decision.DecidedBy != "页面审批员" {
		t.Fatalf("审批结论未记录: %+v", approved.Decision)
	}
	if !auth.Check("TASK-WEB-1", escalation.DemoActionID, escalation.DemoTokenURI, "read").Allowed {
		t.Fatal("API 批准后 mock 任务级授权应放行")
	}

	listRec := serve(t, srv, http.MethodGet, "/api/requests", "", "")
	if listRec.Code != http.StatusOK || !strings.Contains(listRec.Body.String(), req.ID) {
		t.Fatalf("/api/requests 异常: code=%d", listRec.Code)
	}

	dupPayload := `{"decided_by":"页面审批员","note":"补充理由：页面流程中再次确认"}`
	dupRec := serve(t, srv, http.MethodPost, "/api/requests/"+req.ID+"/approve", dupPayload, "application/json")
	if dupRec.Code != http.StatusConflict {
		t.Fatalf("重复批准应 409，实际 %d", dupRec.Code)
	}
}

func TestFormRejectRedirectsAndPersists(t *testing.T) {
	srv, svc, _ := newTestServer(t)
	req := submitDemoRequest(t, svc)

	form := "decided_by=表单审批人&note=范围超出最小必要"
	rec := serve(t, srv, http.MethodPost, "/requests/"+req.ID+"/reject", form, "application/x-www-form-urlencoded")
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("表单拒绝应 303，实际 %d body=%s", rec.Code, rec.Body.String())
	}
	if loc := rec.Header().Get("Location"); loc != "/?done=reject" {
		t.Fatalf("重定向位置错误: %s", loc)
	}
	got, err := svc.Get(req.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != escalation.StatusRejected || got.Decision.Note != "范围超出最小必要" {
		t.Fatalf("拒绝状态/意见未保存: %+v", got)
	}

	indexRec := serve(t, srv, http.MethodGet, "/?done=reject", "", "")
	if !strings.Contains(indexRec.Body.String(), "已拒绝") {
		t.Fatal("拒绝后的 Flash 提示未渲染")
	}
}

func TestAPIMergeReasonsVisibleInAudit(t *testing.T) {
	srv, svc, _ := newTestServer(t)
	submitDemoRequest(t, svc)
	spec := escalation.DemoSpec()
	if _, _, err := svc.Submit(escalation.SubmitInput{
		TaskID:          "TASK-WEB-1",
		AgentID:         "brief-agent",
		Action:          spec.Action,
		Scope:           spec.Scope(),
		MinDurationText: spec.DurationText,
		Reason:          "页面可查看的重复新理由-XYZ",
		Source:          "web-test-dup",
	}); err != nil {
		t.Fatal(err)
	}

	auditRec := serve(t, srv, http.MethodGet, "/api/audit", "", "")
	if auditRec.Code != http.StatusOK {
		t.Fatalf("/api/audit => %d", auditRec.Code)
	}
	body := auditRec.Body.String()
	if !strings.Contains(body, "页面可查看的重复新理由-XYZ") || !strings.Contains(body, `"duplicate_reasons"`) {
		t.Fatalf("审计接口未包含重复理由: %s", body)
	}

	pageRec := serve(t, srv, http.MethodGet, "/", "", "")
	if !strings.Contains(pageRec.Body.String(), "页面可查看的重复新理由-XYZ") {
		t.Fatal("审批页应展示合并保留的新理由")
	}
	if !strings.Contains(pageRec.Body.String(), "已合并 1 次重复申请") {
		t.Fatal("审批页应展示合并次数")
	}
}

func TestAPIUnknownRequestReturns404(t *testing.T) {
	srv, _, _ := newTestServer(t)
	rec := serve(t, srv, http.MethodPost, "/api/requests/REQ-MISSING/approve", `{}`, "application/json")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("未知申请应 404，实际 %d", rec.Code)
	}
}
