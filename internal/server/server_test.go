package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lsafjasf/20261204/internal/handoff"
	"github.com/lsafjasf/20261204/internal/lease"
	"github.com/lsafjasf/20261204/internal/model"
	"github.com/lsafjasf/20261204/internal/router"
	"github.com/lsafjasf/20261204/internal/server"
	"github.com/lsafjasf/20261204/internal/store"
	"github.com/lsafjasf/20261204/mock"
)

type testEnv struct {
	ts *httptest.Server
	lm *lease.Manager
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	reg, err := mock.Load("")
	if err != nil {
		t.Fatalf("mock 加载失败: %v", err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "data", "switch_records.json"))
	if err != nil {
		t.Fatalf("store 打开失败: %v", err)
	}
	lm := lease.NewManager()
	rt := router.New(reg)
	sw := handoff.New(reg, rt, lm, st)
	srv := server.New(server.Deps{Registry: reg, Router: rt, Leases: lm, Store: st, Switch: sw})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return &testEnv{ts: ts, lm: lm}
}

func doJSON(t *testing.T, env *testEnv, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, env.ts.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("请求 %s %s 失败: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return resp.StatusCode, m
}

func getRaw(t *testing.T, env *testEnv, path string) (int, string) {
	t.Helper()
	resp, err := http.Get(env.ts.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func demoSwitchRequest() handoff.Request {
	return handoff.Request{
		Task:        model.Task{ID: "T-WEB-001", Type: "invoice_processing"},
		FromAgentID: "agent-delta",
		Reason:      model.SwitchReason{Code: handoff.ReasonHealthDegraded, Detail: "Web 端演示：健康度下降"},
		Context:     model.HandoffContext{TaskID: "T-WEB-001", TaskType: "invoice_processing", Phase: "validate"},
		UnfinishedActions: []model.UnfinishedAction{
			{ID: "ACT-W1", Title: "开具发票 WEB-INV-1", Kind: "side_effect", SideEffectKey: "billing:invoice:WEB-INV-1", Status: "in_progress", Progress: 0.4},
		},
	}
}

func TestIndexAgentsAndMock(t *testing.T) {
	env := newTestEnv(t)
	status, html := getRaw(t, env, "/")
	if status != http.StatusOK || !strings.Contains(html, "多智能体路由切换控制台") {
		t.Fatalf("首页应返回控制台 HTML，status=%d", status)
	}
	status, raw := getRaw(t, env, "/mock/capabilities.json")
	if status != http.StatusOK || !strings.Contains(raw, "agent-delta") {
		t.Fatalf("本地 mock 端点异常 status=%d", status)
	}
	status, m := doJSON(t, env, "GET", "/api/agents", nil)
	if status != http.StatusOK || m["source"] != "local-mock" {
		t.Fatalf("/api/agents 异常 status=%d body=%v", status, m)
	}
	agents, _ := m["agents"].([]any)
	if len(agents) != 4 {
		t.Fatalf("应有 4 个 mock 执行者，实际 %d", len(agents))
	}
}

func TestRouteEndpoint(t *testing.T) {
	env := newTestEnv(t)
	status, m := doJSON(t, env, "POST", "/api/route", model.Task{ID: "T-R", Type: "invoice_processing"})
	if status != http.StatusOK {
		t.Fatalf("路由接口 status=%d body=%v", status, m)
	}
	if m["selected_agent_id"] != "agent-beta" {
		t.Fatalf("期望选中 agent-beta，实际 %v", m["selected_agent_id"])
	}
}
func TestSwitchAPIThenRecordPageWithReceipt(t *testing.T) {
	env := newTestEnv(t)
	status, m := doJSON(t, env, "POST", "/api/switches", demoSwitchRequest())
	if status != http.StatusCreated {
		t.Fatalf("切换应返回 201，实际 %d body=%v", status, m)
	}
	record, ok := m["record"].(map[string]any)
	if !ok {
		t.Fatalf("响应缺少 record: %v", m)
	}
	id, _ := record["id"].(string)
	if id == "" {
		t.Fatalf("缺少记录 ID: %v", record)
	}
	receipt, _ := record["receipt"].(map[string]any)
	receiptID, _ := receipt["receipt_id"].(string)
	if receiptID == "" || !strings.HasPrefix(receiptID, "RCPT-") {
		t.Fatalf("缺少回执编号: %v", receipt)
	}
	if record["to_agent_id"] != "agent-beta" {
		t.Fatalf("自动路由目标应为 beta: %v", record["to_agent_id"])
	}

	status, m2 := doJSON(t, env, "GET", "/api/switches/"+id, nil)
	if status != http.StatusOK || m2["id"] != id {
		t.Fatalf("查询记录失败 status=%d", status)
	}
	status, v := doJSON(t, env, "GET", "/api/switches/"+id+"/verify", nil)
	if status != http.StatusOK || v["valid"] != true {
		t.Fatalf("回执校验应通过 status=%d body=%v", status, v)
	}
	status, list := doJSON(t, env, "GET", "/api/switches", nil)
	if status != http.StatusOK || int(list["count"].(float64)) < 1 {
		t.Fatalf("记录列表异常 status=%d", status)
	}

	// 切换页落地为带回执的记录 HTML。
	status, html := getRaw(t, env, "/switches/"+id)
	if status != http.StatusOK {
		t.Fatalf("记录页应 200，实际 %d", status)
	}
	for _, want := range []string{receiptID, "回执校验通过", "health_degraded", "billing:invoice:WEB-INV-1", "agent-beta"} {
		if !strings.Contains(html, want) {
			t.Errorf("记录页应包含 %q", want)
		}
	}
	if !strings.HasSuffix(strings.TrimSpace(html), "</html>") {
		t.Fatal("记录页模板应完整渲染（以 </html> 结尾）")
	}
}

func TestFormPostRedirectsToReceiptRecord(t *testing.T) {
	env := newTestEnv(t)
	reqJSON, err := json.Marshal(demoSwitchRequest())
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{}
	form.Set("request_json", string(reqJSON))

	client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.PostForm(env.ts.URL+"/switches", form)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("表单提交应 303，实际 %d body=%s", resp.StatusCode, raw)
	}
	loc := resp.Header.Get("Location")
	if !strings.HasPrefix(loc, "/switches/SW-") {
		t.Fatalf("重定向应落到 /switches/{记录ID}，实际 %q", loc)
	}
	status, html := getRaw(t, env, loc)
	if status != http.StatusOK || !strings.Contains(html, "切换记录与回执") {
		t.Fatalf("落地记录页异常 status=%d", status)
	}
}

func TestLeaseConflictReturns409AndBlocksSwitch(t *testing.T) {
	env := newTestEnv(t)
	key := "billing:invoice:CONFLICT-1"
	status, m := doJSON(t, env, "POST", "/api/leases/claim", map[string]any{
		"side_effect_key": key, "agent_id": "agent-gamma", "ttl_seconds": 3600,
	})
	if status != http.StatusCreated {
		t.Fatalf("预占租约失败 status=%d body=%v", status, m)
	}
	req := demoSwitchRequest()
	req.UnfinishedActions[0].SideEffectKey = key
	status, m = doJSON(t, env, "POST", "/api/switches", req)
	if status != http.StatusConflict {
		t.Fatalf("副作用冲突应返回 409，实际 %d body=%v", status, m)
	}
	if !strings.Contains(fmtSprint(m["error"]), "冲突") {
		t.Fatalf("错误信息应说明冲突: %v", m["error"])
	}
	status, leases := doJSON(t, env, "GET", "/api/leases", nil)
	if status != http.StatusOK {
		t.Fatalf("租约列表失败 %d", status)
	}
	found := false
	for _, l := range leases["leases"].([]any) {
		lm := l.(map[string]any)
		if lm["key"] == key && lm["owner_agent_id"] == "agent-gamma" {
			found = true
		}
	}
	if !found {
		t.Fatal("冲突后租约应仍归 gamma")
	}
}

func TestRecordPageAndAPINotFound(t *testing.T) {
	env := newTestEnv(t)
	status, html := getRaw(t, env, "/switches/SW-MISSING")
	if status != http.StatusNotFound || !strings.Contains(html, "记录不存在") {
		t.Fatalf("缺失记录页应 404 且提示，status=%d", status)
	}
	status, m := doJSON(t, env, "GET", "/api/no-such-api", nil)
	if status != http.StatusNotFound || m["error"] == nil {
		t.Fatalf("未知 API 应 404 JSON，status=%d body=%v", status, m)
	}
}

func fmtSprint(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
