package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestFormActionsUsePostRedirectGet(t *testing.T) {
	srv, _ := newTestServer(t)
	h := srv.Routes()

	form := "operator=" + url.QueryEscape("页面操作员") + "&reason=" + url.QueryEscape("表单撤销原因")
	rec := doRequest(t, h, http.MethodPost, "/attachments/"+demoAtt()+"/revoke", form, "application/x-www-form-urlencoded")
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("表单撤销应 303，实际 %d body=%s", rec.Code, rec.Body.String())
	}
	loc := rec.Header().Get("Location")
	if !strings.Contains(loc, "/references/"+demoAtt()) || !strings.Contains(loc, "done=revoked") {
		t.Fatalf("撤销重定向 Location 异常: %s", loc)
	}

	rec = doRequest(t, h, http.MethodGet, loc, "", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "撤销完成") {
		t.Fatalf("跟随重定向后应显示成功提示: code=%d", rec.Code)
	}

	form = "attachment_id=" + demoAtt() + "&requested_by=" + url.QueryEscape("表单恢复员") +
		"&hint=" + url.QueryEscape("表单提示")
	rec = doRequest(t, h, http.MethodPost, "/references/"+demoRefA1()+"/reauthorize", form, "application/x-www-form-urlencoded")
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("表单重新授权应 303，实际 %d body=%s", rec.Code, rec.Body.String())
	}
	loc = rec.Header().Get("Location")
	if !strings.Contains(loc, "done=reauth") || !strings.Contains(loc, demoRefA1()) {
		t.Fatalf("重新授权重定向 Location 异常: %s", loc)
	}
	rec = doRequest(t, h, http.MethodGet, loc, "", "")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "恢复授权完成") || !strings.Contains(body, "本地 mock 授权中心") {
		t.Fatalf("重定向页应展示恢复成功与 mock 理由: code=%d", rec.Code)
	}

	form = "attachment_id=" + demoAtt()
	rec = doRequest(t, h, http.MethodPost, "/tasks/"+demoTaskRun()+"/finish", form, "application/x-www-form-urlencoded")
	if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "done=cleaned") {
		t.Fatalf("任务结束表单应 303 到 cleaned: code=%d loc=%s", rec.Code, rec.Header().Get("Location"))
	}
}

func TestAPIErrorMapping(t *testing.T) {
	srv, _ := newTestServer(t)
	h := srv.Routes()

	rec := doRequest(t, h, http.MethodGet, "/api/attachments/ATT-NOPE", "", "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("未知附件应 404，实际 %d", rec.Code)
	}
	rec = doRequest(t, h, http.MethodPost, "/api/attachments/ATT-NOPE/revoke", `{"reason":"x"}`, "application/json")
	if rec.Code != http.StatusNotFound {
		t.Errorf("撤销未知附件应 404，实际 %d", rec.Code)
	}
	rec = doRequest(t, h, http.MethodPost, "/api/references/REF-NOPE/reauthorize", `{}`, "application/json")
	if rec.Code != http.StatusNotFound {
		t.Errorf("恢复未知引用应 404，实际 %d", rec.Code)
	}
	rec = doRequest(t, h, http.MethodPost, "/api/references/"+demoRefA1()+"/reauthorize", `{}`, "application/json")
	if rec.Code != http.StatusConflict {
		t.Errorf("活跃引用恢复应 409，实际 %d", rec.Code)
	}
	rec = doRequest(t, h, http.MethodPost, "/api/tasks/"+demoTaskDone()+"/finish", "", "")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("结束已完成任务应 400，实际 %d", rec.Code)
	}
	rec = doRequest(t, h, http.MethodPost, "/api/tasks/TASK-NOPE/finish", "", "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("结束未知任务应 404，实际 %d", rec.Code)
	}

	rec = doRequest(t, h, http.MethodPost, "/api/attachments/"+demoAtt()+"/revoke", `{"reason":"首次撤销"}`, "application/json")
	if rec.Code != http.StatusOK {
		t.Fatalf("首次撤销应 200: %d", rec.Code)
	}
	rec = doRequest(t, h, http.MethodPost, "/api/attachments/"+demoAtt()+"/revoke", `{"reason":"重复撤销"}`, "application/json")
	if rec.Code != http.StatusConflict {
		t.Errorf("重复撤销应 409，实际 %d", rec.Code)
	}
	rec = doRequest(t, h, http.MethodPost, "/api/attachments/"+demoAtt()+"/revoke", `{"operator":"x"}`, "application/json")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("空原因撤销应 400，实际 %d", rec.Code)
	}
}

func demoAtt() string      { return "ATT-0057-SPEC" }
func demoRefA1() string    { return "REF-0057-A1" }
func demoTaskRun() string  { return "TASK-0057-RUN" }
func demoTaskDone() string { return "TASK-0057-DONE" }
